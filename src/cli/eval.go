package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/eval"
	"github.com/arocomputer/diffuse/src/home"
	"github.com/arocomputer/diffuse/src/workspace"
)

// evalCommand runs the selected profile over labelled cases and prints how its
// findings compare with the known defects. It is an explicit, operator-authorized
// run: every case's admitted source goes to the configured provider or agent.
func evalCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("eval", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse eval [DIR] [flags]\nDIR holds <case>/case.json and <case>/repo/ (default ~/.diffuse/evals).")
		flags.PrintDefaults()
	}
	profileName := flags.String("profile", "", "profile to evaluate (default: DIFFUSE_PROFILE, then default_profile)")
	repeat := flags.Int("repeat", 1, "attempts per case, to expose run-to-run variance (1-20)")
	verify := flags.Bool("verify", false, "run the agreement check on each review")
	format := flags.String("format", "text", "output format: text or json")
	positional, err := parseInterspersed(flags, args)
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(positional) > 1 || *repeat < 1 || *repeat > 20 || (*format != "text" && *format != "json") {
		fmt.Fprintln(stderr, "diffuse eval: invalid arguments; use 'diffuse eval --help'")
		return 2
	}
	root := ""
	if len(positional) == 1 {
		root = positional[0]
	} else if base, err := home.Dir(); err == nil {
		root = filepath.Join(base, "evals")
	} else {
		fmt.Fprintln(stderr, "diffuse eval:", err)
		return 3
	}
	cases, err := eval.Load(root)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse eval:", err)
		return 3
	}
	client, profile, err := newInvestigator(config.Overrides{Profile: *profileName, Verify: *verify})
	if err != nil {
		fmt.Fprintln(stderr, "diffuse eval:", err)
		return 2
	}
	defer client.Close()
	used := client.Profile()
	fmt.Fprintf(stderr, "Evaluating %d case(s) x %d attempt(s) with %s (%s). This sends each case's admitted source to the configured provider or agent.\n", len(cases), *repeat, terminalText(used.Adapter), terminalText(firstNonEmpty(used.Model, used.Endpoint, "default model")))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var runs []eval.Run
	for _, c := range cases {
		for attempt := 1; attempt <= *repeat; attempt++ {
			if ctx.Err() != nil {
				break
			}
			runs = append(runs, evalOnce(ctx, client, profile.Verify, c, attempt))
			fmt.Fprintf(stderr, "  %s #%d: %s\n", terminalText(c.Name), attempt, runs[len(runs)-1].Outcome)
		}
	}
	summary := eval.Summarize(cases, runs)
	if *format == "json" {
		if json.NewEncoder(stdout).Encode(struct {
			Profile string       `json:"profile"`
			Runs    []eval.Run   `json:"runs"`
			Summary eval.Summary `json:"summary"`
		}{used.Digest, runs, summary}) != nil {
			return 3
		}
	} else {
		printEval(stdout, runs, summary)
	}
	if ctx.Err() != nil {
		return 130
	}
	return 0
}

// evalOnce reviews one case and scores the result. Preparation failures are failed runs.
func evalOnce(ctx context.Context, client engine.Investigator, verify bool, c eval.Case, attempt int) eval.Run {
	run := eval.Run{Case: c.Name, Attempt: attempt, Outcome: core.Failed}
	repo, base, working, cleanup, err := c.Open(ctx)
	if err != nil {
		run.Reason = "could not open the case"
		return run
	}
	defer cleanup()
	captureCtx, cancel := context.WithTimeout(ctx, time.Minute)
	prepared, err := engine.Prepare(captureCtx, repo, engine.Preparation{Capture: workspace.Options{Base: base, Committed: !working}})
	cancel()
	if err != nil {
		run.Reason = "preparation failed"
		return run
	}
	result := prepared.Review(ctx, client)
	if verify {
		result = prepared.Verify(ctx, client, result)
	}
	run.Outcome, run.Reason = result.Report.Outcome, result.Report.Reason
	run.Score = eval.Match(c, result.Report.Findings)
	run.ElapsedMillis, run.Requests, run.ToolCalls = result.Stats.ElapsedMillis, result.Stats.Requests, result.Stats.ToolCalls
	run.PromptTokens, run.CompletionTokens, run.UsageKnown = result.Stats.PromptTokens, result.Stats.CompletionTokens, result.Stats.UsageKnown
	if result.Verification != nil {
		run.Verification, run.Dropped = result.Verification, result.Verification.Rejected
	}
	return run
}

func printEval(out io.Writer, runs []eval.Run, s eval.Summary) {
	fmt.Fprintf(out, "%-24s %-3s %-10s %8s %7s %9s %6s %8s\n", "case", "#", "outcome", "findings", "matched", "unmatched", "missed", "seconds")
	for _, r := range runs {
		fmt.Fprintf(out, "%-24.24s %-3d %-10s %8d %7d %9d %6d %8.1f\n", terminalText(r.Case), r.Attempt, r.Outcome, r.Score.Findings, r.Score.Matched, r.Score.Unmatched, r.Score.Missed, float64(r.ElapsedMillis)/1000)
	}
	rate := func(p *float64) string {
		if p == nil {
			return "n/a"
		}
		return fmt.Sprintf("%.0f%%", *p*100)
	}
	fmt.Fprintf(out, "\n%d run(s), %d incomplete. Precision %s, recall %s (%d matched, %d unmatched, %d missed).\n", s.Runs, s.Incomplete, rate(s.Precision), rate(s.Recall), s.Matched, s.Unmatched, s.Missed)
	fmt.Fprintf(out, "Clean-case runs with findings: %d of %d. Provider requests: %d; elapsed %.1fs", s.CleanRunsWithNoise, s.CleanRuns, s.Requests, float64(s.ElapsedMillis)/1000)
	if s.AllUsageKnown {
		fmt.Fprintf(out, "; tokens %d in, %d out", s.PromptTokens, s.CompletionTokens)
	}
	fmt.Fprintln(out, ".\nUnmatched findings count as noise only if the labels are complete.")
}
