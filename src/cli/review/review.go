// Package review is `diffuse review` and `review show`: capture the change, run the
// configured reviewer, save the result (history.go) and print it (render.go) or
// publish it. It must not judge a review itself or call a provider directly.
package review

import (
	"cmp"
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
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/reviews"
)

// Run handles `diffuse review`: args[0] is "review" and the rest its arguments, or
// "show" and the arguments of `review show`. It never exits the process.
func Run(args []string, stdout, stderr io.Writer) int {
	rest := args[1:]
	if len(rest) > 0 && rest[0] == "show" {
		return show(rest[1:], stdout, stderr)
	}
	return review(rest, stdout, stderr)
}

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

// review captures the change, runs the configured reviewer over it, saves the result and
// optionally posts it to the pull request. Everything about how it runs (provider,
// model, budgets, sandbox) comes from the config; the flags say what to review, and
// --verify adds the verification pass for one run.
func review(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("base", "", "compare against this revision (default: the repository's default branch)")
	working := flags.Bool("working", false, "review uncommitted changes, new files included, instead of committed branch work")
	instructions := flags.String("instructions", "", "extra guidance for this run, such as a focus area (at most 4000 bytes)")
	format := flags.String("format", "text", "output format: text or json")
	post := flags.Bool("publish", false, "post the review to the GitHub pull request this CI job runs for (see docs/github.md)")
	dryRun := flags.Bool("dry-run", false, "show what would be sent and to whom, without calling anything")
	verify := flags.Bool("verify", false, "re-check the findings with a second pass of the same reviewer, about one more run (config: verify = true)")
	var allow, deny pathFlags
	flags.Var(&allow, "allow-path", "send this exact withheld file anyway (repeatable; may disclose secrets)")
	flags.Var(&deny, "exclude-path", "withhold this exact file (repeatable)")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*format != "text" && *format != "json") || len(*instructions) > engine.MaxInstructions || (*dryRun && *post) {
		fmt.Fprintln(stderr, "diffuse review: invalid arguments; use 'diffuse review --help'")
		return 2
	}
	var target github.Target
	if *post {
		var err error
		if target, err = github.TargetFromEnv(os.Getenv, os.ReadFile); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 2
		}
	}
	// A dry run needs no working reviewer; it only names the destination if one exists.
	var client engine.Investigator
	var settings config.Settings
	if !*dryRun {
		var err error
		if client, settings, err = agents.Open(); errors.Is(err, config.ErrNotConfigured) && term.Interactive() {
			fmt.Fprintln(stderr, "\n  Nothing is set up yet, so let's do that first.")
			if code := manage.Run([]string{"setup"}, stderr, stderr); code != 0 {
				return code
			}
			client, settings, err = agents.Open()
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 2
		}
		defer client.Close()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// What the pull request already carries is read before the review so the reviewer
	// can be told; a failure to read it costs one line, never the review.
	var reported []string
	if *post {
		fetching, done := context.WithTimeout(ctx, time.Minute)
		posted, err := github.Reported(fetching, target)
		done()
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review: could not read the pull request's earlier findings, reviewing without them:", err)
		}
		reported = alreadyReported(posted)
	}
	// Bound capture separately; the reviewer's own timeout bounds model investigation.
	captureCtx, cancel := context.WithTimeout(ctx, time.Minute)
	prepared, err := engine.Prepare(captureCtx, ".", engine.Preparation{Capture: capture.Options{Base: *base, Committed: !*working, IncludeUntracked: *working}, Disclosure: capture.Policy{Allow: allow, Deny: deny}, Instructions: *instructions, Reported: reported})
	cancel()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: preparation failed:", err)
		if ctx.Err() != nil {
			return 130
		}
		return 3
	}
	if *dryRun {
		return printDryRun(stdout, prepared, destination(), *format)
	}
	// A change that looks written by the reviewer's own family goes to the other
	// agent when one is signed in; otherwise the review runs as configured, with a word.
	if author := prepared.Author(); author != capture.Unknown && author == agents.Family(settings) {
		if other, otherSettings, ok := agents.Other(ctx, settings, author); ok {
			defer other.Close()
			client, settings = other, otherSettings
			fmt.Fprintf(stderr, "Reviewing with %s: this change looks %s-authored, and a different family often catches more\n", manage.ReviewerName(settings), author)
		} else {
			name := settings.Kind
			if name == "diffuse" {
				name = settings.Model
			}
			fmt.Fprintf(stderr, "Reviewing with %s\nThis change looks %s-authored and is reviewed by %s; a different family often catches more.\n", manage.ReviewerName(settings), author, name)
		}
	} else {
		fmt.Fprintf(stderr, "Reviewing with %s\n", manage.ReviewerName(settings))
	}
	used := client.Profile()
	for _, excluded := range prepared.Exclusions() {
		fmt.Fprintf(stderr, "Excluded %s (%s)\n", term.Text(excluded.Path), term.Text(excluded.Reason))
	}
	digest := used.Digest
	if *instructions != "" {
		sum := sha256.Sum256([]byte(*instructions))
		digest += "+instructions:" + hex.EncodeToString(sum[:8])
		fmt.Fprintf(stderr, "Instructions: %s\n", term.Text(firstLine(*instructions, 200)))
	}
	if len(reported) > 0 {
		sum := sha256.Sum256([]byte(strings.Join(reported, "\n")))
		digest += "+reported:" + hex.EncodeToString(sum[:8])
		fmt.Fprintf(stderr, "Already reported on the pull request: %d finding(s), told to the reviewer\n", len(reported))
	}
	verifying := *verify || settings.Verify
	if verifying {
		sum := sha256.Sum256([]byte(share.Verify))
		digest += "+verify:" + hex.EncodeToString(sum[:8])
	}
	if guidance := prepared.Request().Guidance; guidance != "" {
		sum := sha256.Sum256([]byte(guidance))
		digest += "+guidance:" + hex.EncodeToString(sum[:8])
		fmt.Fprintf(stderr, "Guidance: %s\n", capture.GuidancePath)
	}
	if why := prepared.GuidanceIgnored(); why != "" {
		fmt.Fprintf(stderr, "Guidance ignored: %s in the base revision is not used because %s\n", capture.GuidancePath, why)
	}
	id := reviews.ID(prepared.Request().Identity, digest)
	history := openHistory(ctx, stderr)
	if history.begin(id, prepared.Request().Identity.HeadSHA) {
		fmt.Fprintln(stderr, "Review ID:", id)
	}
	result := prepared.Review(ctx, client)
	if verifying {
		fmt.Fprintln(stderr, "Verifying the findings with a second pass")
		result = prepared.Verify(ctx, client, share.Verify, result)
	}
	history.finish(id, result)
	var outputErr error
	switch {
	case *format == "json" && history.recording():
		outputErr = json.NewEncoder(stdout).Encode(struct {
			engine.ReviewResult
			ReviewID string `json:"review_id"`
		}{result, id})
	case *format == "json":
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		outputErr = encoder.Encode(result)
	default:
		scope := "--working"
		if !*working {
			scope = fmt.Sprintf("%s…HEAD", cmp.Or(*base, fmt.Sprintf("%.8s", prepared.Request().Identity.BaseSHA)))
		}
		view := reviewView{Scope: scope, Reviewer: headerReviewer(used)}
		if history.recording() {
			view.ID, view.Log = id, history.logPath(id, result)
		}
		t := term.New(stdout)
		outputErr = renderReview(stdout, t, renderWidth(t.Width()), view, result)
	}
	if outputErr != nil {
		fmt.Fprintln(stderr, "diffuse review: output failed")
		return 3
	}
	if *post {
		// A cancelled review still posts its check, so the pull request shows the run
		// was stopped; that goes out on a fresh short budget since ctx is already done.
		publishing, finish := context.WithTimeout(ctx, 2*time.Minute)
		if ctx.Err() != nil {
			publishing, finish = context.WithTimeout(context.Background(), 15*time.Second)
		}
		published, err := github.Publish(publishing, target, id, result)
		finish()
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 3
		}
		if result.Report.Outcome == report.Cancelled {
			if published.CheckRun {
				fmt.Fprintf(stderr, "Published the cancelled check to %s#%d.\n", target.Repo, target.Number)
			} else {
				fmt.Fprintf(stderr, "diffuse review: --publish: the cancelled check was not posted (the token may lack checks: write)\n")
			}
		} else {
			fmt.Fprintf(stderr, "Published to %s#%d: %d new inline comment(s), %d in the review body, %d already posted; summary updated.\n", target.Repo, target.Number, published.Inline, published.InBody, published.Repeated)
		}
	}
	return reviewExit(result.Report)
}

// maxReportedTitle cuts each already-reported title, so one comment cannot fill the list.
const maxReportedTitle = 160

// alreadyReported turns what earlier runs posted on the pull request, newest first,
// into the request's already_reported entries, "path:line title" each, within
// engine.MaxReported in all. Comment text is data: control characters are stripped
// and each title is cut at maxReportedTitle bytes, so an entry can never read as a
// line of instructions.
func alreadyReported(posted []github.Posted) []string {
	clean := func(text string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, text)
	}
	var entries []string
	size := 0
	for _, p := range posted {
		title := clean(strings.Join(strings.Fields(p.Title), " "))
		if len(title) > maxReportedTitle {
			title = strings.ToValidUTF8(title[:maxReportedTitle], "")
		}
		entry := fmt.Sprintf("%s:%d %s", clean(p.Path), p.Line, title)
		if size += len(entry); size > engine.MaxReported {
			break
		}
		entries = append(entries, entry)
	}
	return entries
}

// destination names the configured reviewer for a dry run without building it, so a
// dry run works before sign-in or a key exists.
func destination() string {
	settings, err := agents.Resolve()
	if err != nil {
		return "no reviewer set up (" + err.Error() + ")"
	}
	return manage.ReviewerName(settings)
}

// printDryRun shows exactly what a review would send: the change identity, the files
// and commentable lines, what is withheld, the repository guidance, and the
// destination. Nothing is called.
func printDryRun(out io.Writer, prepared *engine.Prepared, where, format string) int {
	request := prepared.Request()
	if format == "json" {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if encoder.Encode(struct {
			Destination string              `json:"destination"`
			Request     report.Request      `json:"request"`
			Exclusions  []capture.Exclusion `json:"exclusions"`
		}{where, request, prepared.Exclusions()}) != nil {
			return 3
		}
		return 0
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Would review %d changed file(s) with %d commentable line(s).\n", len(request.ChangedFiles), len(request.Lines))
	fmt.Fprintf(&text, "Base %.12s, head %.12s.\nDestination: %s\n", request.Identity.BaseSHA, request.Identity.HeadSHA, term.Text(where))
	for _, name := range request.ChangedFiles {
		fmt.Fprintf(&text, "  %s\n", term.Text(name))
	}
	for _, excluded := range prepared.Exclusions() {
		fmt.Fprintf(&text, "Withheld: %s (%s)\n", term.Text(excluded.Path), term.Text(excluded.Reason))
	}
	if request.Guidance != "" {
		fmt.Fprintf(&text, "Guidance: %s (from the base revision)\n", capture.GuidancePath)
	}
	if why := prepared.GuidanceIgnored(); why != "" {
		fmt.Fprintf(&text, "Guidance ignored: %s in the base revision is not used because %s\n", capture.GuidancePath, why)
	}
	if _, err := io.WriteString(out, text.String()); err != nil {
		return 3
	}
	return 0
}

// reviewExit keeps incomplete execution distinct from completed reviews with findings.
func reviewExit(rep report.Report) int {
	switch rep.Outcome {
	case report.Completed:
		if len(rep.Findings) != 0 {
			return 1
		}
		return 0
	case report.Partial:
		return 4
	case report.Cancelled:
		return 130
	default:
		return 3
	}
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
