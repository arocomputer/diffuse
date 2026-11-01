package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/arocomputer/diffuse/src/backend"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/github"
	"github.com/arocomputer/diffuse/src/records"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/workspace"
)

// pathFlags collects exact operator disclosure paths, not repository glob rules.
type pathFlags []string

func (p *pathFlags) String() string { return strings.Join(*p, ", ") }
func (p *pathFlags) Set(value string) error {
	if value == "" {
		return fmt.Errorf("path must not be empty")
	}
	*p = append(*p, value)
	return nil
}

// review captures the change, runs the selected profile over it, saves the result and
// optionally posts it to the pull request. Everything about how it runs (provider,
// model, budgets, sandbox) comes from the profile; the flags only say what to review.
func review(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	profileName := flags.String("profile", "", "profile to use (default: DIFFUSE_PROFILE, then default_profile)")
	base := flags.String("base", "", "compare against this revision (default: the repository's default branch)")
	working := flags.Bool("working", false, "review uncommitted changes instead of committed branch work")
	untracked := flags.Bool("include-untracked", false, "with --working, include untracked files")
	instructions := flags.String("instructions", "", "extra guidance for this run, such as a focus area (at most 4000 bytes)")
	format := flags.String("format", "text", "output format: text or json")
	publish := flags.Bool("publish", false, "post the review to the GitHub pull request this CI job runs for (see docs/github.md)")
	dryRun := flags.Bool("dry-run", false, "show what would be sent and to whom, without calling anything")
	var allow, deny pathFlags
	flags.Var(&allow, "allow-path", "send this exact withheld file anyway (repeatable; may disclose secrets)")
	flags.Var(&deny, "exclude-path", "withhold this exact file (repeatable)")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*format != "text" && *format != "json") || (*untracked && !*working) || len(*instructions) > engine.MaxInstructions || (*dryRun && *publish) {
		fmt.Fprintln(stderr, "diffuse review: invalid arguments; use 'diffuse review --help'")
		return 2
	}
	var target github.Target
	if *publish {
		var err error
		if target, err = github.TargetFromEnv(os.Getenv, os.ReadFile); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 2
		}
	}
	// A dry run needs no working profile; it only names the destination if one exists.
	var client engine.Investigator
	if !*dryRun {
		var err error
		if client, _, err = backend.Open(*profileName); errors.Is(err, config.ErrNotConfigured) && interactive() {
			fmt.Fprintln(stderr, "\n  Nothing is set up yet, so let's do that first.")
			if code := setupCommand(nil, stderr, stderr); code != 0 {
				return code
			}
			client, _, err = backend.Open(*profileName)
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 2
		}
		defer client.Close()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Bound capture separately; the runner's timeout bounds model investigation.
	captureCtx, cancel := context.WithTimeout(ctx, time.Minute)
	prepared, err := engine.Prepare(captureCtx, ".", engine.Preparation{Capture: workspace.Options{Base: *base, Committed: !*working, IncludeUntracked: *untracked}, Disclosure: workspace.Policy{Allow: allow, Deny: deny}, Instructions: *instructions})
	cancel()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: preparation failed:", err)
		if ctx.Err() != nil {
			return 130
		}
		return 3
	}
	if *dryRun {
		return printDryRun(stdout, prepared, destination(*profileName), *format)
	}
	used := client.Profile()
	fmt.Fprintf(stderr, "Reviewing with %s\n", destinationOf(used))
	for _, excluded := range prepared.Exclusions() {
		fmt.Fprintf(stderr, "Excluded %s (%s)\n", terminalText(excluded.Path), terminalText(excluded.Reason))
	}
	digest := used.Digest
	if *instructions != "" {
		sum := sha256.Sum256([]byte(*instructions))
		digest += "+instructions:" + hex.EncodeToString(sum[:8])
		fmt.Fprintf(stderr, "Instructions: %s\n", terminalText(firstLine(*instructions, 200)))
	}
	id := records.ID(prepared.Request().Identity, digest)
	history := openHistory(ctx, stderr)
	if history.begin(id, prepared.Request().Identity.HeadSHA) {
		fmt.Fprintln(stderr, "Review ID:", id)
	}
	result := prepared.Review(ctx, client)
	history.finish(id, result)
	var outputErr error
	if *format == "json" && history.recording(id) {
		outputErr = json.NewEncoder(stdout).Encode(struct {
			engine.ReviewResult
			ReviewID string `json:"review_id"`
		}{result, id})
	} else {
		outputErr = renderReview(stdout, result, *format)
	}
	if outputErr != nil {
		fmt.Fprintln(stderr, "diffuse review: output failed")
		return 3
	}
	if *publish && ctx.Err() == nil {
		publishing, finish := context.WithTimeout(ctx, 2*time.Minute)
		published, err := github.Publish(publishing, target, id, result)
		finish()
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 3
		}
		if published.Skipped {
			fmt.Fprintln(stderr, "Review", id, "was already posted to this pull request; nothing new published.")
		} else {
			fmt.Fprintf(stderr, "Published to %s#%d: %d inline comment(s), %d in the review body.\n", target.Repo, target.Number, published.Inline, published.InBody)
		}
	}
	return reviewExit(result.Report)
}

// destinationOf names where a review's source goes, from the execution profile.
func destinationOf(p runner.Profile) string {
	if p.Endpoint != "" {
		return fmt.Sprintf("%s, model %s", terminalText(p.Endpoint), terminalText(p.Model))
	}
	return fmt.Sprintf("%s agent (model %s)", terminalText(p.Adapter), terminalText(firstNonEmpty(p.Model, "default")))
}

// destination describes a profile for a dry run without building it, so a dry run
// works before sign-in or a key exists.
func destination(selected string) string {
	_, profile, err := backend.Resolve(selected)
	if err != nil {
		return "no profile configured (" + err.Error() + ")"
	}
	switch profile.Kind {
	case "claude", "codex", "command":
		return fmt.Sprintf("%s agent (model %s)", profile.Kind, firstNonEmpty(profile.Model, "default"))
	}
	return fmt.Sprintf("%s, model %s", profile.Endpoint, profile.Model)
}

// printDryRun shows exactly what a review would send: the change identity, the files
// and commentable lines, what is withheld, and the destination. Nothing is called.
func printDryRun(out io.Writer, prepared *engine.Prepared, where, format string) int {
	request := prepared.Request()
	if format == "json" {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if encoder.Encode(struct {
			Destination string                `json:"destination"`
			Request     core.ReviewRequest    `json:"request"`
			Exclusions  []workspace.Exclusion `json:"exclusions"`
		}{where, request, prepared.Exclusions()}) != nil {
			return 3
		}
		return 0
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Would review %d changed file(s) with %d commentable line(s).\n", len(request.ChangedFiles), len(request.Lines))
	fmt.Fprintf(&text, "Base %.12s, head %.12s.\nDestination: %s\n", request.Identity.BaseSHA, request.Identity.HeadSHA, terminalText(where))
	for _, name := range request.ChangedFiles {
		fmt.Fprintf(&text, "  %s\n", terminalText(name))
	}
	for _, excluded := range prepared.Exclusions() {
		fmt.Fprintf(&text, "Withheld: %s (%s)\n", terminalText(excluded.Path), terminalText(excluded.Reason))
	}
	if _, err := io.WriteString(out, text.String()); err != nil {
		return 3
	}
	return 0
}

// reviewExit keeps incomplete execution distinct from completed reviews with findings.
func reviewExit(report core.ReviewReport) int {
	switch report.Outcome {
	case core.Completed:
		if len(report.Findings) != 0 {
			return 1
		}
		return 0
	case core.Partial:
		return 4
	case core.Cancelled:
		return 130
	default:
		return 3
	}
}

// renderReview never prints unescaped terminal control sequences from model/source data.
func renderReview(output io.Writer, result engine.ReviewResult, format string) error {
	if format == "json" {
		encoder := json.NewEncoder(output)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Review %s: %d finding(s), %d reviewed file(s)\n", terminalText(string(result.Report.Outcome)), len(result.Report.Findings), len(result.Report.ReviewedFiles))
	if result.Report.Reason != "" {
		fmt.Fprintf(&text, "%s\n", terminalText(result.Report.Reason))
	}
	for _, finding := range result.Report.Findings {
		fmt.Fprintf(&text, "\n%s:%d: %s\n%s\n  + %s\n", terminalText(finding.Path), finding.Line, terminalText(finding.Title), terminalText(finding.Body), terminalText(finding.Evidence))
	}
	fmt.Fprintf(&text, "\nProvider requests: %d; tool calls: %d\n", result.Stats.Requests, result.Stats.ToolCalls)
	if result.Stats.UsageKnown {
		fmt.Fprintf(&text, "Reported tokens: %d input, %d completion\n", result.Stats.PromptTokens, result.Stats.CompletionTokens)
	}
	_, err := io.WriteString(output, text.String())
	return err
}

// terminalText makes model and source data safe to print: control, format (bidi,
// zero-width), separator and invalid-UTF-8 content is escaped, and a backslash is
// doubled so escapes stay unambiguous. Printable non-ASCII text is kept readable.
func terminalText(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&out, `\x%02x`, text[i])
		case r == '\\':
			out.WriteString(`\\`)
		case unicode.IsPrint(r):
			out.WriteRune(r)
		default:
			quoted := strconv.QuoteRuneToASCII(r)
			out.WriteString(quoted[1 : len(quoted)-1])
		}
		i += size
	}
	return out.String()
}

// firstLine returns the first line of text, cut to at most limit bytes on a rune boundary.
func firstLine(text string, limit int) string {
	if line, _, found := strings.Cut(text, "\n"); found {
		text = line + "…"
	}
	if len(text) > limit {
		text = strings.ToValidUTF8(text[:limit], "") + "…"
	}
	return text
}
