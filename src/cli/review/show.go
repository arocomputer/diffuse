package review

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/publish/github"
	"github.com/arocomputer/diffuse/src/store/reviews"
)

// parseInterspersed parses flags that may appear before or after positional
// arguments, returning the positionals in order. The standard parser stops at the
// first non-flag, which would turn `show --format json ID` into a wrong ID.
func parseInterspersed(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

// stateExit maps the state of a review that has no result yet to an exit code.
func stateExit(state reviews.State) int {
	switch state {
	case reviews.Running:
		return 3
	default: // failed without a result, cancelled, interrupted
		return 4
	}
}

type summary struct {
	ID        string        `json:"id"`
	State     reviews.State `json:"state"`
	HeadSHA   string        `json:"head_sha"`
	Findings  *int          `json:"findings,omitempty"`
	UpdatedAt time.Time     `json:"updated_at"`
}

func summarize(r reviews.Record) summary {
	s := summary{ID: r.ID, State: r.Effective(), HeadSHA: r.HeadSHA, UpdatedAt: r.UpdatedAt}
	if r.Result != nil {
		n := r.Result.Report.IssueCount()
		s.Findings = &n
	}
	return s
}

// show reopens a saved review from the local history: the newest for HEAD, or the
// one named by an ID or a unique ID prefix. It reads only local history.
func show(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("review show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse review show [ID] [flags]")
		flags.PrintDefaults()
	}
	format := flags.String("format", "text", "output format: text, markdown or json")
	all := flags.Bool("all", false, "include unconfirmed findings from older reviews")
	positional, err := parseInterspersed(flags, args)
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(positional) > 1 || !validFormat(*format) {
		fmt.Fprintln(stderr, "diffuse review show: invalid arguments; use 'diffuse review show --help'")
		return 2
	}
	root, head, err := capture.Locate(context.Background(), ".")
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		return 2
	}
	history, err := reviews.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		return 3
	}
	var record reviews.Record
	if len(positional) == 1 {
		record, err = history.Get(positional[0])
	} else {
		record, err = history.Latest(head)
	}
	if errors.Is(err, reviews.ErrNotFound) {
		fmt.Fprintln(stderr, "diffuse review show: no matching review")
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		if errors.Is(err, reviews.ErrAmbiguous) {
			return 2
		}
		return 3
	}
	if record.Result == nil {
		fmt.Fprintf(stderr, "diffuse review show: review %s is %s and has no result yet\n", record.ID, record.Effective())
		return stateExit(record.Effective())
	}
	if *format == "json" {
		if json.NewEncoder(stdout).Encode(struct {
			summary
			engine.ReviewResult
		}{summarize(record), *record.Result}) != nil {
			return 3
		}
		return 0
	}
	if *format == "markdown" {
		if _, err := fmt.Fprintln(stdout, github.Markdown(*record.Result)); err != nil {
			return 3
		}
		return 0
	}
	identity := record.Result.Report.Identity
	view := reviewView{Scope: fmt.Sprintf("%.8s…%.8s", identity.BaseSHA, identity.HeadSHA), Reviewer: headerReviewer(record.Result.Profile), ID: record.ID, All: *all}
	if _, err := os.Stat(history.LogPath(record.ID)); err == nil {
		view.Log = history.LogPath(record.ID)
	}
	t := term.New(stdout)
	if err := renderReview(stdout, t, renderWidth(t.Width()), view, *record.Result); err != nil {
		return 3
	}
	return 0
}
