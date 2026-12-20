// Package review runs local and CI reviews and reopens saved results.
package review

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/publish/github"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

// Run dispatches reviews and their history with the command name in args[0].
func Run(args []string, stdout, stderr io.Writer) int {
	rest := args[1:]
	switch args[0] {
	case "history":
		return history(rest, stdout, stderr)
	case "feedback":
		return feedback(rest, stdout, stderr)
	case "recheck":
		return startReview(rest, stdout, stderr, options{resume: true})
	}
	if len(rest) > 0 && rest[0] == "feedback" {
		return feedback(rest[1:], stdout, stderr)
	}
	if len(rest) > 0 && rest[0] == "show" {
		return show(rest[1:], stdout, stderr)
	}
	return review(rest, stdout, stderr)
}

func review(args []string, stdout, stderr io.Writer) int {
	return startReview(args, stdout, stderr, options{})
}

func startReview(args []string, stdout, stderr io.Writer, opts options) int {
	opts.directory = "."
	if err := opts.parse(args, stderr); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if opts.resume {
		if opts.prior == nil {
			record, err := chooseRecord(stdout, true, opts.format == "text")
			if errors.Is(err, term.ErrCancelled) {
				return 0
			}
			if err != nil {
				fmt.Fprintln(stderr, "diffuse recheck:", err)
				return 2
			}
			opts.prior = &record
		}
		opts.working = opts.working || working(*opts.prior)
		opts.noLocal = opts.prior.Scope.NoLocal
		if opts.base == "" {
			opts.base = opts.prior.Result.Report.Identity.BaseSHA
		}
	}
	var target github.Target
	if opts.publish {
		var err error
		if target, err = github.TargetFromEnv(os.Getenv, os.ReadFile); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 2
		}
	} else if !opts.working && os.Getenv("GITHUB_REPOSITORY") != "" {
		target, _ = github.ReviewTargetFromEnv(os.Getenv, os.ReadFile)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return execute(ctx, opts, target, stdout, stderr, nil)
}

// Pull reports the chosen model before reviewing a pinned PR. The caller persists and publishes the result.
func Pull(ctx context.Context, directory, base string, target github.Target, selected func(string)) (engine.ReviewResult, error) {
	var result engine.ReviewResult
	opts := options{selected: selected, directory: directory, base: base, publish: true}
	code := execute(ctx, opts, target, io.Discard, io.Discard, &result)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if code != 0 {
		return result, fmt.Errorf("review failed (exit %d)", code)
	}
	return result, nil
}

// allows keeps the operator's personal Claude sign-in out of published and
// automatic reviews.
func (o options) allows(s config.Settings) error {
	if p, _ := config.Find(s.Provider); o.publish && p.External {
		return errors.New("The Claude provider works for local reviews only. Use another provider to publish")
	}
	return nil
}

func execute(ctx context.Context, opts options, target github.Target, stdout, stderr io.Writer, pending *engine.ReviewResult) int {
	settings, configErr := config.Current()
	if pending == nil && !opts.dryRun && errors.Is(configErr, config.ErrNotConfigured) && term.Interactive() {
		term.New(stderr).Say("Choose a reviewer to begin.")
		if code := manage.Run([]string{"setup"}, stderr, stderr); code != 0 {
			return code
		}
		settings, configErr = config.Current()
	}
	if configErr != nil && (!opts.dryRun || opts.level != "" || opts.authorLab != "") {
		fmt.Fprintln(stderr, "diffuse review:", configErr)
		return 2
	}
	var client, verifier *harness.Client
	var selected, verification config.Settings
	var reason string
	choose := func(r report.Request) error {
		var err error
		selected, reason, err = opts.selectModel(ctx, settings, r, target)
		if err == nil {
			err = opts.allows(selected)
		}
		if err == nil && !opts.dryRun {
			client, err = harness.Connect(selected)
		}
		return err
	}
	deferred := opts.needsChanges(settings.ReviewModels)
	if configErr == nil && !deferred {
		if err := choose(report.Request{}); err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 2
		}
	}
	if id := settings.ReviewModels.Verification; opts.verify && id != "" {
		var err error
		verification, err = settings.ForModel(id)
		if err == nil {
			err = opts.allows(verification)
		}
		if err == nil && !opts.dryRun {
			verifier, err = harness.Connect(verification)
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review: verifier:", err)
			return 2
		}
	}
	t := term.New(stdout)
	if opts.format != "text" {
		t = term.New(io.Discard)
	}
	restore := t.HideCursor()
	defer func() { restore() }()
	input := engine.Preparation{
		CodeMode:   settings.CodeMode,
		Capture:    capture.Options{Base: opts.base, Committed: !opts.working, IncludeUntracked: opts.working},
		Disclosure: capture.Policy{Allow: opts.allow, Deny: opts.deny},
		Site:       opts.site, VideoBase: opts.videoBase, Verify: opts.verify,
		Instructions: opts.instructions,
	}
	if opts.resume {
		input.Disclosure.PriorDeny = opts.prior.Scope.Deny
	}
	if err := opts.local(ctx, &input); err != nil {
		if ctx.Err() != nil {
			return 130
		}
		fmt.Fprintln(stderr, "diffuse review: preparation failed:", err)
		return 3
	}
	var historyLimit string
	if opts.publish {
		input.Reported, historyLimit = previousFindings(ctx, target, stderr)
	}
	captureCtx, cancel := context.WithTimeout(ctx, time.Minute)
	done := t.Working("Reading changes")
	prepared, err := engine.Prepare(captureCtx, opts.directory, input)
	done()
	cancel()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: preparation failed:", err)
		if ctx.Err() != nil {
			return 130
		}
		return 3
	}
	request := prepared.Request()
	if configErr != nil {
		if err := prepared.Link(ctx, nil); err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 3
		}
		where := configErr.Error()
		if errors.Is(configErr, config.ErrNotConfigured) {
			where = "No reviewer · run diffuse setup"
		}
		return printDryRun(stdout, prepared, where, opts.format, opts.working)
	}
	if deferred {
		if err := choose(request); err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 2
		}
	}
	if len(request.Repositories) > 0 {
		linkCtx, stop := context.WithTimeout(ctx, time.Minute)
		approved := approvedLinks(linkCtx, opts, target, settings, selected, verification)
		err = prepared.Link(linkCtx, approved)
		stop()
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 3
		}
		request = prepared.Request()
	}
	if opts.dryRun {
		where := destination(selected, verification, reason, opts.verbose || opts.format == "json")
		return printDryRun(stdout, prepared, where, opts.format, opts.working)
	}
	if len(request.Reported) < len(input.Reported) {
		historyLimit = strings.TrimSpace(historyLimit + " Earlier findings outside the review scope could not be reassessed.")
	}
	if opts.publish {
		if err := target.CheckHead(request.Identity.HeadSHA); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 3
		}
	}
	if opts.selected != nil {
		opts.selected(selected.Model)
	}
	printScope(stderr, prepared, request)
	digest := client.Profile().Digest
	if verifier == nil {
		verifier = client
	} else {
		digest += "+verification:" + verifier.Profile().Digest
	}
	link := target.PullRequestURL(request.Identity.HeadSHA)
	scope := sessions.Scope{Working: opts.working, NoLocal: opts.noLocal, Base: opts.base, Deny: opts.deny, Provider: selected.Provider, Automatic: opts.publish}
	if len(input.Disclosure.PriorDeny) > 0 {
		scope.Deny = append(scope.Deny, input.Disclosure.PriorDeny...)
		slices.Sort(scope.Deny)
		scope.Deny = slices.Compact(scope.Deny)
	}
	if pending != nil {
		scope.Branch = target.HeadRef
		scope.Repository = target.Repo
	} else {
		scope.Branch = capture.Branch(ctx, opts.directory, request.Identity.HeadSHA)
	}
	if opts.prior != nil {
		scope.Thread = cmp.Or(opts.prior.Scope.Thread, opts.prior.ID)
		digest += "\x00parent:" + opts.prior.ID
	}
	digest += fmt.Sprintf("\x00branch:%s\x00working:%t\x00no-local:%t\x00pr:%s", scope.Branch, scope.Working, scope.NoLocal, link)
	id := sessions.ID(request, digest)
	store, err := historyStore(ctx, opts.directory, &scope)
	if err == nil && !opts.publish && t.Interactive() && term.Interactive() && os.Getenv("CI") == "" {
		if saved, ok := unchanged(store, id, opts.prior, request); ok {
			restore()
			restore = func() {}
			choice, err := t.Select("No code changes · "+term.Text(reviewName(saved)), []term.Choice{{Label: "Open saved review", Detail: term.Text(saved.Result.Profile.Model)}, {Label: "Review again", Detail: term.Text(selected.Model)}}, 0, os.Stdin)
			if errors.Is(err, term.ErrCancelled) {
				return 0
			}
			if err != nil {
				fmt.Fprintln(stderr, "diffuse review:", err)
				return 3
			}
			if choice == 0 {
				if err := writeReview(stdout, "text", savedView(saved, opts.verbose), *saved.Result); err != nil {
					return 3
				}
				return reviewExit(saved.Result.Report)
			}
			restore = t.HideCursor()
		}
	}
	if err == nil {
		err = store.Begin(id, request.Identity.HeadSHA, scope, time.Now().UTC())
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: cannot save history:", err)
		store = nil
	}
	result, transcript := runReview(ctx, t, prepared, client, verifier, opts.verbose && opts.format == "text")
	if historyLimit != "" && (result.Report.Outcome == report.Completed || result.Report.Outcome == report.Partial) {
		result.Report.Outcome = report.Partial
		result.Report.Reason = strings.TrimSpace(result.Report.Reason + " " + historyLimit)
	}
	view := reviewView{Transcript: transcript, Verbose: opts.verbose, Scope: "Working tree", PullRequestURL: link}
	view.ID = finishHistory(store, stderr, id, result, view.PullRequestURL)
	if pending != nil {
		*pending = result
		return 0
	}
	if !opts.working {
		view.Scope = scopeLabel(scope)
	}
	if err := writeReview(stdout, opts.format, view, result); err != nil {
		fmt.Fprintln(stderr, "diffuse review: output failed")
		return 3
	}
	if opts.publish {
		if err := publish(ctx, target, result, stderr); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 3
		}
	}
	return reviewExit(result.Report)
}

func reviewExit(rep report.Report) int {
	switch rep.Outcome {
	case report.Completed:
		if rep.IssueCount() != 0 {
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
