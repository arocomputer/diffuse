package review

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/home"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

func localStore(ctx context.Context) (*sessions.Store, error) {
	root, _, err := capture.Locate(ctx, ".")
	if err != nil {
		return nil, err
	}
	return sessions.Open(root)
}

func (o *options) local(ctx context.Context, input *engine.Preparation) error {
	if o.publish {
		return nil
	}
	if !o.noLocal {
		if err := personal(ctx, input); err != nil {
			return err
		}
	}
	if o.recheck != "" {
		store, err := localStore(ctx)
		if err != nil {
			return err
		}
		record, err := store.Get(o.recheck)
		if err != nil {
			return err
		}
		o.prior = &record
	}
	return priorFindings(input, o.prior)
}

func personal(ctx context.Context, input *engine.Preparation) error {
	dir, err := home.Dir()
	if err != nil {
		return err
	}
	input.PersonalPath = "AGENTS.md"
	data, err := home.ReadFile(filepath.Join(dir, input.PersonalPath), capture.MaxGuidanceBytes)
	if errors.Is(err, os.ErrNotExist) {
		input.PersonalPath = "rules.md"
		data, err = home.ReadFile(filepath.Join(dir, input.PersonalPath), capture.MaxGuidanceBytes)
	}
	if len(data) == 0 {
		input.PersonalPath = ""
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot read personal instructions: %w", err)
	}
	input.LocalRules = string(data)
	store, err := localStore(ctx)
	if err != nil {
		return err
	}
	if input.Feedback, err = store.Feedback(); err != nil {
		return err
	}
	return nil
}

func priorFindings(input *engine.Preparation, record *sessions.Record) error {
	if record == nil {
		return nil
	}
	if record.Result == nil {
		return fmt.Errorf("review has no result")
	}
	for _, f := range record.Result.Report.Findings {
		entry := fmt.Sprintf("%s:%d%s %s", f.Path, f.Line, f.SideLabel(), f.Title)
		input.Reported = append(input.Reported, engine.PriorFinding{Path: f.Path, Text: entry})
	}
	for _, check := range record.Result.Report.Rechecks {
		entry := strings.TrimPrefix(check.Previous, report.FixedPrefix)
		originalPath, _, ok := strings.Cut(entry, ":")
		if !ok || originalPath == "" {
			return fmt.Errorf("saved assessment has no original path")
		}
		if check.Status == "fixed" || check.Status == "unverified" && strings.HasPrefix(check.Previous, report.FixedPrefix) {
			entry = report.FixedPrefix + entry
		}
		input.Reported = append(input.Reported, engine.PriorFinding{Path: originalPath, Text: entry})
	}
	if len(input.Reported) == 0 {
		return fmt.Errorf("review has no findings to recheck")
	}
	return nil
}

func feedback(args []string, out, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "Usage: diffuse feedback\nChoose a local finding to accept, dismiss or clear. Open diffuse history to pick a specific run.")
		return 0
	}
	if len(args) == 0 {
		return pickFeedback(out, stderr, nil)
	}
	if !(len(args) == 3 && args[2] == "clear" || len(args) == 4 && (args[2] == "accept" || args[2] == "dismiss")) {
		fmt.Fprintln(stderr, "Usage: diffuse review feedback ID NUMBER {accept|dismiss} 'reason'  or  diffuse review feedback ID NUMBER clear")
		return 2
	}
	index, err := strconv.Atoi(args[1])
	if err != nil || index < 1 {
		return 2
	}
	store, err := localStore(context.Background())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 3
	}
	record, err := store.Get(args[0])
	if err != nil || record.Result == nil || index > len(record.Result.Report.Findings) {
		fmt.Fprintln(stderr, "No matching saved review and finding number")
		return 2
	}
	var reason string
	if len(args) == 4 {
		reason = strings.TrimSpace(args[3])
		if err := capture.CheckGuidance(reason); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	f := engine.NewView(*record.Result).Findings[index-1]
	if err := store.SetFeedback(f, args[2], reason); err != nil {
		fmt.Fprintln(stderr, err)
		return 3
	}
	fmt.Fprintf(out, "Updated feedback for finding %d · %s\n", index, term.Text(f.Title))
	return 0
}
