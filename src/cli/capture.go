package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/workspace"
)

// capture prints the pinned input manifest for diagnosis; it is reached as `debug capture`
// and is not part of the review workflow.
func capture(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("debug capture", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("base", "", "comparison revision; defaults to HEAD, or a locally discovered branch in committed mode")
	committed := flags.Bool("committed", false, "capture committed branch changes from their unique merge-base, ignoring dirty files")
	untracked := flags.Bool("include-untracked", false, "include non-ignored untracked files")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse debug capture: unexpected positional argument")
		return 2
	}
	if *committed && *untracked {
		fmt.Fprintln(stderr, "diffuse debug capture: --committed cannot include untracked files")
		return 2
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, time.Minute)
	defer cancel()
	snapshot, err := workspace.Capture(ctx, ".", workspace.Options{Base: *base, IncludeUntracked: *untracked, Committed: *committed})
	if err != nil {
		fmt.Fprintln(stderr, "diffuse debug capture:", err)
		return 1
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(snapshot); err != nil {
		fmt.Fprintln(stderr, "diffuse debug capture: cannot write manifest")
		return 1
	}
	return 0
}
