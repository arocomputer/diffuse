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
	"github.com/arocomputer/diffuse/src/store/sessions"
)

// parseInterspersed accepts flags on either side of the review ID, unlike flag.Parse.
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

func stateExit(state sessions.State) int {
	switch state {
	case sessions.Running:
		return 3
	default:
		return 4
	}
}

type summary struct {
	ID        string         `json:"id"`
	State     sessions.State `json:"state"`
	HeadSHA   string         `json:"head_sha"`
	Findings  *int           `json:"findings,omitempty"`
	UpdatedAt time.Time      `json:"updated_at"`
}

func summarize(r sessions.Record) summary {
	s := summary{ID: r.ID, State: r.Effective(), HeadSHA: r.HeadSHA, UpdatedAt: r.UpdatedAt}
	if r.Result != nil {
		n := r.Result.Report.IssueCount()
		s.Findings = &n
	}
	return s
}

func show(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("review show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse review show [ID] [flags]")
		flags.PrintDefaults()
	}
	format := flags.String("format", "text", "output format: text, markdown or json")
	verbose := flags.Bool("verbose", false, "show review ID, usage and tool log location")
	all := flags.Bool("all", false, "include unconfirmed findings")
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
	history, err := sessions.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		return 3
	}
	var record sessions.Record
	if len(positional) == 1 {
		record, err = history.Get(positional[0])
	} else {
		record, err = history.Latest(head)
	}
	if errors.Is(err, sessions.ErrNotFound) {
		fmt.Fprintln(stderr, "diffuse review show: no matching review")
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		if errors.Is(err, sessions.ErrAmbiguous) {
			return 2
		}
		return 3
	}
	if record.Result == nil {
		fmt.Fprintf(stderr, "diffuse review show: review is %s and has no result yet\n", term.Text(string(record.Effective())))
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
	view := savedView(record, *verbose)
	view.All = *all
	if _, err := os.Stat(history.LogPath(record.ID)); err == nil {
		view.Log = history.LogPath(record.ID)
	}
	if err := writeReview(stdout, *format, view, *record.Result); err != nil {
		return 3
	}
	return 0
}
