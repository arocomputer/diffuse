// Command evals scores the configured reviewer against labelled changes, so a prompt, model,
// or experiment is judged by numbers. It is development tooling run through
// `./x evals`, not part of the diffuse binary.
//
// Every case's admitted source is sent to the configured provider: running
// this is an explicit, operator-authorized act and never part of ./x check.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/harness"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("evals", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: ./x evals [flags] [DIR]\nDIR is one case (it holds case.json), or holds <case>/case.json or <group>/<case>/case.json, each with repo/ or base/ and head/ (default ./evals).")
		flags.PrintDefaults()
	}
	repeat := flags.Int("repeat", 1, "attempts per case, to expose run-to-run variance (1-20)")

	format := flags.String("format", "text", "output format: text or json")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 || *repeat < 1 || *repeat > 20 || (*format != "text" && *format != "json") {
		flags.Usage()
		return 2
	}
	root := "evals"
	if flags.NArg() == 1 {
		root = flags.Arg(0)
	}
	cases, err := Load(root)
	if err != nil {
		fmt.Fprintln(stderr, "evals:", err)
		return 3
	}
	client, err := harness.Open()
	if err != nil {
		fmt.Fprintln(stderr, "evals:", err)
		return 2
	}
	used := client.Profile()
	fmt.Fprintf(stderr, "Evaluating %d case(s) x %d attempt(s) with %s (%s). This sends each case's admitted source to the configured provider.\n", len(cases), *repeat, used.Adapter, used.Model)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var runs []Run
	blocked := false
attempts:
	for _, c := range cases {
		for attempt := 1; attempt <= *repeat; attempt++ {
			if ctx.Err() != nil {
				break
			}
			result := evalOnce(ctx, client, c, attempt)
			runs = append(runs, result)
			fmt.Fprintf(stderr, "  %s #%d: %s\n", c.Name, attempt, result.Outcome)
			if result.Outcome == report.Failed {
				switch result.Reason {
				case "Provider returned HTTP 401", "Provider returned HTTP 402", "Provider returned HTTP 403", "Provider returned HTTP 429":
					fmt.Fprintf(stderr, "Stopping evaluations after %s. Check provider access, billing or rate limits.\n", result.Reason)
					blocked = true
					break attempts
				}
			}
		}
	}
	summary := Summarize(cases, runs)
	if *format == "json" {
		if json.NewEncoder(stdout).Encode(struct {
			Profile string  `json:"profile"`
			Runs    []Run   `json:"runs"`
			Summary Summary `json:"summary"`
		}{used.Digest, runs, summary}) != nil {
			return 3
		}
	} else {
		printResults(stdout, runs, summary)
	}
	if ctx.Err() != nil {
		return 130
	}
	if blocked {
		return 3
	}
	return 0
}

// evalOnce reviews one case and scores the result. Failures to open or prepare a case
// are failed runs, never silently skipped.
func evalOnce(ctx context.Context, client engine.Investigator, c Case, attempt int) Run {
	run := Run{Case: c.Name, Attempt: attempt, Outcome: report.Failed}
	repo, base, working, cleanup, err := c.Open(ctx)
	if err != nil {
		run.Reason = "could not open the case"
		return run
	}
	defer cleanup()
	captureCtx, cancel := context.WithTimeout(ctx, time.Minute)
	prepared, err := engine.Prepare(captureCtx, repo, engine.Preparation{Capture: capture.Options{Base: base, Committed: !working}})
	cancel()
	if err != nil {
		run.Reason = "preparation failed"
		return run
	}
	result := prepared.Review(ctx, client)
	run.Outcome, run.Reason, run.Log = result.Report.Outcome, result.Report.Reason, result.Log
	if run.Outcome == report.Completed || run.Outcome == report.Partial {
		run.Title, run.Summary = result.Report.Title, result.Report.Summary
		run.Findings = result.Report.Findings
		run.Score = Match(c, run.Findings)
	}
	run.ElapsedMillis, run.Requests, run.ToolCalls = result.Stats.ElapsedMillis, result.Stats.Requests, result.Stats.ToolCalls
	run.PromptTokens, run.CompletionTokens, run.UsageKnown = result.Stats.PromptTokens, result.Stats.CompletionTokens, result.Stats.UsageKnown
	return run
}

// lastLines returns at most n trailing non-empty lines of text, the end of a
// reviewer's log, where the error is.
func lastLines(text string, n int) []string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

func printResults(out io.Writer, runs []Run, s Summary) {
	fmt.Fprintf(out, "%-24s %-3s %-10s %8s %7s %9s %6s %8s\n", "case", "#", "outcome", "findings", "matched", "unmatched", "missed", "seconds")
	for _, r := range runs {
		fmt.Fprintf(out, "%-24.24s %-3d %-10s %8d %7d %9d %6d %8.1f\n", r.Case, r.Attempt, r.Outcome, r.Score.Findings, r.Score.Matched, r.Score.Unmatched, r.Score.Missed, float64(r.ElapsedMillis)/1000)
	}
	for _, r := range runs {
		for _, noise := range r.Score.Noise {
			fmt.Fprintf(out, "  %s #%d unmatched  %s\n", r.Case, r.Attempt, noise)
		}
		for _, missing := range r.Score.Missing {
			fmt.Fprintf(out, "  %s #%d missed     %s\n", r.Case, r.Attempt, missing)
		}
		if r.Outcome != report.Completed && r.Outcome != report.Partial {
			fmt.Fprintf(out, "  %s #%d %-9s  %s\n", r.Case, r.Attempt, r.Outcome, r.Reason)
			for _, line := range lastLines(r.Log, 20) {
				fmt.Fprintf(out, "      %s\n", line)
			}
		}
	}
	rate := func(p *float64) string {
		if p == nil {
			return "n/a"
		}
		return fmt.Sprintf("%.0f%%", *p*100)
	}
	fmt.Fprintf(out, "\n%d run(s), %d incomplete. Precision %s, recall %s (%d matched, %d unmatched, %d missed).\n", s.Runs, s.Incomplete, rate(s.Precision), rate(s.Recall), s.Matched, s.Unmatched, s.Missed)
	fmt.Fprintf(out, "Clean cases scored: %d passed, %d with findings, %d inconclusive.\n", s.CleanPasses, s.CleanRunsWithNoise, s.CleanRuns-s.CleanPasses-s.CleanRunsWithNoise)
	fmt.Fprintf(out, "Provider requests: %d; elapsed %.1fs", s.Requests, float64(s.ElapsedMillis)/1000)
	if s.AllUsageKnown {
		fmt.Fprintf(out, "; tokens %d in, %d out", s.PromptTokens, s.CompletionTokens)
	}
	fmt.Fprintln(out, ".\nUnmatched findings count as noise only if the labels are complete.")
}
