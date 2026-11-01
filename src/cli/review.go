package main

import (
	"context"
	"encoding/json"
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

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/store"
	"github.com/arocomputer/diffuse/src/worker"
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

// review wires the real backend; flags and terminal presentation stay in the CLI.
func review(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	profileName := flags.String("profile", "", "named profile from config.toml; default: DIFFUSE_PROFILE, then default_profile")
	endpoint := flags.String("endpoint", "", "override the profile's exact Chat Completions URL; HTTPS or literal loopback HTTP")
	model := flags.String("model", "", "override the profile's model identifier; no automatic fallback")
	keyEnv := flags.String("api-key-env", "", "override the environment variable holding the provider key (default DIFFUSE_API_KEY); unset is allowed for local servers")
	base := flags.String("base", "", "comparison branch; default uses unique locally recorded remote HEAD")
	working := flags.Bool("working", false, "explicitly review working-tree input instead of committed branch changes")
	untracked := flags.Bool("include-untracked", false, "include non-ignored untracked input; requires --working")
	format := flags.String("format", "text", "output format: text or json")
	timeout := flags.Duration("timeout", 0, "investigation time budget (1s to 1h, whole seconds; default 5m)")
	requests := flags.Int("max-requests", 0, "maximum provider requests (1 to 64; default 12)")
	tools := flags.Int("max-tool-calls", 0, "maximum read/search calls (1 to 512; default 64)")
	tokens := flags.Int("max-completion-tokens", 0, "per-request completion token ceiling (1 to 16384; default 4096)")
	databaseEnv := flags.String("database-env", "", "optionally persist work in PostgreSQL via this environment variable")
	scope := flags.String("scope", "", "stable operator-defined review scope; required with --database-env")
	jobKey := flags.String("job-key", "", "explicit idempotency key; required with --database-env")
	var allow, deny pathFlags
	flags.Var(&allow, "allow-path", "explicitly admit an exact captured sensitive/configuration path; repeatable")
	flags.Var(&deny, "exclude-path", "withhold an exact captured path from both revisions; repeatable")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*format != "text" && *format != "json") || (*untracked && !*working) || strings.ContainsAny(*keyEnv, "=\x00") || *requests < 0 || *tools < 0 || *tokens < 0 || *timeout < 0 {
		fmt.Fprintln(stderr, "diffuse review: invalid arguments; use 'diffuse review --help'")
		return 2
	}
	if (*databaseEnv != "" && (*scope == "" || *jobKey == "" || os.Getenv(*databaseEnv) == "")) || (*databaseEnv == "" && (*scope != "" || *jobKey != "")) {
		fmt.Fprintln(stderr, "diffuse review: durable mode requires --database-env, --scope and --job-key together")
		return 2
	}
	client, err := newClient(config.Overrides{Profile: *profileName, Endpoint: *endpoint, Model: *model, APIKeyEnv: *keyEnv, Timeout: durationText(*timeout), MaxRequests: *requests, MaxToolCalls: *tools, MaxCompletionTokens: *tokens})
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review:", err)
		return 2
	}
	defer client.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var database *store.Store
	var generation int64
	if *databaseEnv != "" {
		connection, finish := context.WithTimeout(ctx, 15*time.Second)
		database, err = store.Open(connection, os.Getenv(*databaseEnv))
		if err == nil {
			generation, err = database.Generation(connection, *scope)
		}
		finish()
		if database != nil {
			defer database.Close()
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 3
		}
	}
	// Bound capture separately; the runner's timeout bounds model investigation.
	captureCtx, cancel := context.WithTimeout(ctx, time.Minute)
	prepared, err := engine.Prepare(captureCtx, ".", engine.Preparation{Capture: workspace.Options{Base: *base, Committed: !*working, IncludeUntracked: *untracked}, Disclosure: workspace.Policy{Allow: allow, Deny: deny}})
	cancel()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: preparation failed:", err)
		if ctx.Err() != nil {
			return 130
		}
		return 3
	}
	fmt.Fprintf(stderr, "Review endpoint: %s; model: %s\n", terminalText(*endpoint), terminalText(*model))
	for _, excluded := range prepared.Exclusions() {
		fmt.Fprintf(stderr, "Excluded %s (%s)\n", terminalText(excluded.Path), terminalText(excluded.Reason))
	}
	var result engine.ReviewResult
	var jobID string
	superseded := false
	if database == nil {
		result = prepared.Review(ctx, client)
	} else {
		job, persistErr := worker.RecordReview(ctx, database, prepared, client, *scope, *jobKey, generation)
		jobID = job.ID
		if job.ID != "" {
			fmt.Fprintln(stderr, "Review ID:", job.ID)
		}
		if persistErr != nil {
			fmt.Fprintln(stderr, "diffuse review:", persistErr)
			if ctx.Err() != nil {
				return 130
			}
			return 3
		}
		if job.Result == nil {
			fmt.Fprintln(stderr, "diffuse review: no terminal result was recorded")
			return 3
		}
		result = *job.Result
		superseded = job.Superseded
		if superseded {
			fmt.Fprintln(stderr, "Review was superseded by newer work; this result is historical.")
		}
	}
	var outputErr error
	if *format == "json" && jobID != "" {
		outputErr = json.NewEncoder(stdout).Encode(struct {
			engine.ReviewResult
			JobID      string `json:"job_id"`
			Superseded bool   `json:"superseded"`
		}{result, jobID, superseded})
	} else {
		outputErr = renderReview(stdout, result, *format)
	}
	if outputErr != nil {
		fmt.Fprintln(stderr, "diffuse review: output failed")
		return 3
	}
	if superseded {
		return 4
	}
	return reviewExit(result.Report)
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
