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
	"github.com/arocomputer/diffuse/src/store/reviews"
)

// Run dispatches review and review show with the command name in args[0].
func Run(args []string, stdout, stderr io.Writer) int {
	rest := args[1:]
	if len(rest) > 0 && rest[0] == "feedback" {
		return feedback(rest[1:], stdout, stderr)
	}
	if len(rest) > 0 && rest[0] == "show" {
		return show(rest[1:], stdout, stderr)
	}
	return review(rest, stdout, stderr)
}

func review(args []string, stdout, stderr io.Writer) int {
	var opts options
	if err := opts.parse(args, stderr); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	var target github.Target
	if opts.publish {
		var err error
		if target, err = github.TargetFromEnv(os.Getenv, os.ReadFile); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 2
		}
	} else if !opts.working && !opts.dryRun && os.Getenv("GITHUB_REPOSITORY") != "" {
		target, _ = github.ReviewTargetFromEnv(os.Getenv, os.ReadFile)
	}
	var client *harness.Client
	if !opts.dryRun {
		var err error
		if client, err = harness.Open(); errors.Is(err, config.ErrNotConfigured) && term.Interactive() {
			term.New(stderr).Say("Choose a reviewer to begin.")
			if code := manage.Run([]string{"setup"}, stderr, stderr); code != 0 {
				return code
			}
			client, err = harness.Open()
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 2
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	t := term.New(stdout)
	if opts.format != "text" {
		t = term.New(io.Discard)
	}
	defer t.HideCursor()()
	input := engine.Preparation{
		Capture:    capture.Options{Base: opts.base, Committed: !opts.working, IncludeUntracked: opts.working},
		Disclosure: capture.Policy{Allow: opts.allow, Deny: opts.deny},
		Site:       opts.site, VideoBase: opts.videoBase, Verify: opts.verify,
		Instructions: opts.instructions,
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
	prepared, err := engine.Prepare(captureCtx, ".", input)
	done()
	cancel()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: preparation failed:", err)
		if ctx.Err() != nil {
			return 130
		}
		return 3
	}
	if opts.dryRun {
		return printDryRun(stdout, prepared, destination(), opts.format)
	}
	request := prepared.Request()
	if len(request.Reported) < len(input.Reported) {
		historyLimit = strings.TrimSpace(historyLimit + " Earlier findings outside the review scope could not be reassessed.")
	}
	if opts.publish {
		if err := target.CheckHead(request.Identity.HeadSHA); err != nil {
			fmt.Fprintln(stderr, "diffuse review: --publish:", err)
			return 3
		}
	}
	printScope(stderr, prepared, request)
	id := reviews.ID(request, client.Profile().Digest)
	store := beginHistory(ctx, stderr, id, request.Identity.HeadSHA)
	if store != nil && (!t.Animated() || !term.New(stderr).Interactive()) {
		fmt.Fprintln(stderr, "Review ID:", id)
	}
	result := runReview(ctx, t, prepared, client)
	if historyLimit != "" && (result.Report.Outcome == report.Completed || result.Report.Outcome == report.Partial) {
		result.Report.Outcome = report.Partial
		result.Report.Reason = strings.TrimSpace(result.Report.Reason + " " + historyLimit)
	}
	view := reviewView{Scope: "Working tree", PullRequestURL: target.PullRequestURL(request.Identity.HeadSHA)}
	view.ID = finishHistory(store, stderr, id, result, view.PullRequestURL)
	if !opts.working {
		view.Scope = fmt.Sprintf("%s…HEAD", cmp.Or(opts.base, fmt.Sprintf("%.8s", request.Identity.BaseSHA)))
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
