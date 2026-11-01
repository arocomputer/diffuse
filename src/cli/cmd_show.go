package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/store"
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

// history is the repository's review store as seen by one `review` run. Saving is
// best effort: a history failure is reported but never blocks or fails a review.
type history struct {
	store  *store.Store
	stderr io.Writer
	active bool
}

func openHistory(ctx context.Context, stderr io.Writer) *history {
	h := &history{stderr: stderr}
	root, _, err := engine.Locate(ctx, ".")
	if err == nil {
		h.store, err = store.Open(root)
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: history unavailable, result will not be saved:", err)
		h.store = nil
	}
	return h
}

// Get returns a saved record and marks the run as recorded.
func (h *history) Get(id string) (store.Record, error) {
	if h.store == nil {
		return store.Record{}, store.ErrNotFound
	}
	record, err := h.store.Get(id)
	h.active = h.active || err == nil
	return record, err
}

func (h *history) begin(id, head string) bool {
	if h.store == nil {
		return false
	}
	if err := h.store.Begin(id, head, time.Now().UTC()); err != nil {
		fmt.Fprintln(h.stderr, "diffuse review: cannot save history:", err)
		return false
	}
	h.active = true
	return true
}

func (h *history) finish(id string, result engine.ReviewResult) {
	if h.active && h.store != nil {
		if err := h.store.Finish(id, result, time.Now().UTC()); err != nil {
			fmt.Fprintln(h.stderr, "diffuse review: cannot save result:", err)
			h.active = false
		}
	}
}

func (h *history) recording(string) bool { return h.active }

// stateExit maps the state of a review that has no result yet to an exit code.
func stateExit(state store.State) int {
	switch state {
	case store.Running:
		return 3
	default: // failed without a result, cancelled, interrupted
		return 4
	}
}

type summary struct {
	ID        string      `json:"id"`
	State     store.State `json:"state"`
	HeadSHA   string      `json:"head_sha"`
	Findings  *int        `json:"findings,omitempty"`
	UpdatedAt time.Time   `json:"updated_at"`
}

func summarize(r store.Record) summary {
	s := summary{ID: r.ID, State: r.Effective(), HeadSHA: r.HeadSHA, UpdatedAt: r.UpdatedAt}
	if r.Result != nil {
		n := len(r.Result.Report.Findings)
		s.Findings = &n
	}
	return s
}

// showCommand reopens a saved review from the local history: the newest for HEAD, or the
// one named by an ID or a unique ID prefix. It reads files only: no model or network.
func showCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("review show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse review show [ID] [flags]")
		flags.PrintDefaults()
	}
	format := flags.String("format", "text", "output format: text or json")
	positional, err := parseInterspersed(flags, args)
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(positional) > 1 || (*format != "text" && *format != "json") {
		fmt.Fprintln(stderr, "diffuse review show: invalid arguments; use 'diffuse review show --help'")
		return 2
	}
	root, head, err := engine.Locate(context.Background(), ".")
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		return 2
	}
	reviews, err := store.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		return 3
	}
	var record store.Record
	if len(positional) == 1 {
		record, err = reviews.Get(positional[0])
	} else {
		record, err = reviews.Latest(head)
	}
	if errors.Is(err, store.ErrNotFound) {
		fmt.Fprintln(stderr, "diffuse review show: no matching review")
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review show: %v\n", err)
		if errors.Is(err, store.ErrAmbiguous) {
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
	identity := record.Result.Report.Identity
	view := reviewView{Scope: fmt.Sprintf("%.8s…%.8s", identity.BaseSHA, identity.HeadSHA), Reviewer: headerReviewer(record.Result.Profile), ID: record.ID}
	term := New(stdout)
	if err := renderReview(stdout, term, renderWidth(term.Width()), view, *record.Result); err != nil {
		return 3
	}
	return 0
}
