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
	"github.com/arocomputer/diffuse/src/records"
	"github.com/arocomputer/diffuse/src/workspace"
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
	store  *records.Store
	stderr io.Writer
	active bool
}

func openHistory(ctx context.Context, stderr io.Writer) *history {
	h := &history{stderr: stderr}
	root, _, err := workspace.Locate(ctx, ".")
	if err == nil {
		h.store, err = records.Open(root)
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: history unavailable, result will not be saved:", err)
		h.store = nil
	}
	return h
}

// Get returns a saved record and marks the run as recorded.
func (h *history) Get(id string) (records.Record, error) {
	if h.store == nil {
		return records.Record{}, records.ErrNotFound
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

// statusExit maps a record's state to the documented `review status` exit code.
func statusExit(state records.State) int {
	switch state {
	case records.Completed:
		return 0
	case records.Running:
		return 3
	case records.Partial, records.Failed:
		return 4
	default: // cancelled, interrupted
		return 5
	}
}

type summary struct {
	ID        string        `json:"id"`
	State     records.State `json:"state"`
	HeadSHA   string        `json:"head_sha"`
	Findings  *int          `json:"findings,omitempty"`
	UpdatedAt time.Time     `json:"updated_at"`
}

func summarize(r records.Record) summary {
	s := summary{ID: r.ID, State: r.Effective(), HeadSHA: r.HeadSHA, UpdatedAt: r.UpdatedAt}
	if r.Result != nil {
		n := len(r.Result.Report.Findings)
		s.Findings = &n
	}
	return s
}

func (s summary) line() string {
	findings := ""
	if s.Findings != nil {
		findings = fmt.Sprintf("; %d finding(s)", *s.Findings)
	}
	return fmt.Sprintf("%s: %s%s; head %.8s; %s", s.ID, s.State, findings, s.HeadSHA, s.UpdatedAt.Local().Format("2006-01-02 15:04"))
}

// recordCommand serves `review show|status|list|prune` from the local history. It
// reads files only: no model, network or database.
func recordCommand(args []string, stdout, stderr io.Writer) int {
	action := args[0]
	flags := flag.NewFlagSet("review "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintf(stderr, "Usage: diffuse review %s%s [flags]\n", action, map[string]string{"show": " [ID]", "status": " [ID | --commit SHA]", "list": "", "prune": ""}[action])
		flags.PrintDefaults()
	}
	format := flags.String("format", "text", "output format: text or json")
	commit := new(string)
	limit := new(int)
	keep := new(int)
	switch action {
	case "status":
		commit = flags.String("commit", "", "commit (or unique prefix) to report on; default HEAD")
	case "list":
		limit = flags.Int("limit", 20, "newest reviews to show")
	case "prune":
		keep = flags.Int("keep", 50, "newest reviews to keep for this repository")
	}
	positional, err := parseInterspersed(flags, args[1:])
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	takesID := action == "show" || action == "status"
	if len(positional) > 1 || (len(positional) == 1 && !takesID) || (*format != "text" && *format != "json") || (*commit != "" && len(positional) == 1) || *limit < 0 || *keep < 0 {
		fmt.Fprintf(stderr, "diffuse review %s: invalid arguments; use 'diffuse review %s --help'\n", action, action)
		return 2
	}
	root, head, err := workspace.Locate(context.Background(), ".")
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review %s: %v\n", action, err)
		return 2
	}
	store, err := records.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review %s: %v\n", action, err)
		return 3
	}
	emit := func(value any, text string) int {
		if *format == "json" {
			if json.NewEncoder(stdout).Encode(value) != nil {
				return 3
			}
		} else if _, err := io.WriteString(stdout, text); err != nil {
			return 3
		}
		return 0
	}
	switch action {
	case "list":
		all, err := store.List(*limit)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review list:", err)
			return 3
		}
		rows := make([]summary, 0, len(all))
		text := ""
		for _, record := range all {
			rows = append(rows, summarize(record))
			text += rows[len(rows)-1].line() + "\n"
		}
		return emit(rows, text)
	case "prune":
		removed, err := store.Prune(*keep)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse review prune:", err)
			return 3
		}
		return emit(map[string]int{"removed": removed}, fmt.Sprintf("Removed %d review(s).\n", removed))
	}
	var record records.Record
	switch {
	case len(positional) == 1:
		record, err = store.Get(positional[0])
	case *commit != "":
		record, err = store.Latest(*commit)
	default:
		record, err = store.Latest(head)
	}
	if errors.Is(err, records.ErrNotFound) {
		fmt.Fprintf(stderr, "diffuse review %s: no matching review\n", action)
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "diffuse review %s: %v\n", action, err)
		if errors.Is(err, records.ErrAmbiguous) {
			return 2
		}
		return 3
	}
	state := record.Effective()
	if action == "status" {
		current := summarize(record)
		if code := emit(current, current.line()+"\n"); code != 0 {
			return code
		}
		return statusExit(state)
	}
	if record.Result == nil {
		fmt.Fprintf(stderr, "diffuse review show: review %s is %s and has no result yet\n", record.ID, state)
		return statusExit(state)
	}
	if *format == "json" {
		return emit(struct {
			summary
			engine.ReviewResult
		}{summarize(record), *record.Result}, "")
	}
	fmt.Fprintf(stdout, "Review ID: %s; head %.8s\n", record.ID, record.HeadSHA)
	if err := renderReview(stdout, *record.Result, "text"); err != nil {
		return 3
	}
	return 0
}
