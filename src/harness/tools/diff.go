package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/capture"
)

var diffDefinition = Definition{
	Name:        "diff",
	Description: "Use path=\"\" with start=1 to inspect the next unread changed lines across files. Repeat in one batch for successive pages. A named path includes context and uses 1-based patch row start. Count up to 200. Columns are base line, head line, then - deletion, + addition or unchanged context. A dash in a number column means absent. Returned lines count as reads. Follow the next start until complete.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"start":{"type":"integer","minimum":1},"count":{"type":"integer","minimum":1,"maximum":200}},"required":["path","start","count"],"additionalProperties":false}`),
}

func (s *Session) diff(ctx context.Context, arguments []byte) Result {
	var args struct {
		Path         *string
		Start, Count int
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("diff takes path, start and count: %v", err)
	}
	if args.Path == nil {
		return refuse("diff requires a path")
	}
	path := *args.Path
	var rows []capture.DiffLine
	var more bool
	var err error
	if path == "" {
		if args.Start != 1 || args.Count < 1 || args.Count > diffPageSize {
			return refuse("unread diff requires start=1 and count between 1 and 200")
		}
		rows, more, err = s.unreadDiff(ctx, args.Count)
	} else {
		rows, more, err = s.source.Patch(ctx, path, args.Start, args.Count)
	}
	if err != nil {
		return refuse("%v", err)
	}
	var text bytes.Buffer
	text.WriteString(diffHeader)
	for i, row := range rows {
		writeRow(&text, row, path == "" && (i == 0 || rows[i-1].Path != row.Path), i > 0)
	}
	spans := s.recordDiff(rows)
	if more && path == "" {
		text.WriteString("[more unread changes: repeat with start=1]")
	} else if more {
		fmt.Fprintf(&text, "[truncated: continue at start=%d]", args.Start+len(rows))
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n"), Spans: spans}
}

const diffPageSize = 200

const diffHeader = "base\thead\tchange\n"

// InitialDiff supplies the first inspection without a provider round trip.
// Only complete rows that fit in the brief may become evidence.
func (s *Session) InitialDiff(ctx context.Context, limit int) Result {
	if len(s.request.Lines) > diffPageSize {
		return s.changedRows(ctx, limit)
	}
	var text bytes.Buffer
	var spans []Event
	text.WriteString(diffHeader)
paths:
	for _, path := range s.changed {
		if ctx.Err() != nil {
			break
		}
		for start := 1; ; {
			rows, more, err := s.source.Patch(ctx, path, start, diffPageSize)
			if err != nil {
				break
			}
			for i, row := range rows {
				before := text.Len()
				writeRow(&text, row, start == 1 && i == 0, true)
				if text.Len() > limit {
					text.Truncate(before)
					spans = append(spans, s.recordDiff(rows[:i])...)
					break paths
				}
			}
			spans = append(spans, s.recordDiff(rows)...)
			if !more {
				break
			}
			start += len(rows)
		}
	}
	if text.Len() == len(diffHeader) {
		return Result{}
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n"), Spans: spans}
}

func (s *Session) changedRows(ctx context.Context, limit int) Result {
	rows, _, err := s.unreadDiff(ctx, 8*diffPageSize)
	if err != nil {
		return Result{}
	}
	var text bytes.Buffer
	text.WriteString("Changed lines only. +head or -base line number, then text.\n")
	count := 0
	for i, row := range rows {
		before := text.Len()
		if i == 0 || rows[i-1].Path != row.Path {
			fmt.Fprintf(&text, "@@ %q\n", row.Path)
		}
		if row.Head == 0 {
			fmt.Fprintf(&text, "-%d\t%s\n", row.Base, row.Text)
		} else {
			fmt.Fprintf(&text, "+%d\t%s\n", row.Head, row.Text)
		}
		if text.Len() > limit {
			text.Truncate(before)
			break
		}
		count++
	}
	if count == 0 {
		return Result{}
	}
	spans := s.recordDiff(rows[:count])
	return Result{Text: strings.TrimSuffix(text.String(), "\n"), Spans: spans}
}

func writeRow(text *bytes.Buffer, row capture.DiffLine, fileHeader, separate bool) {
	if fileHeader {
		fmt.Fprintf(text, "@@ %q\n", row.Path)
	} else if row.HunkStart && separate {
		text.WriteString("@@\n")
	}
	switch {
	case row.Base == 0:
		fmt.Fprintf(text, "-\t%d\t+%s\n", row.Head, row.Text)
	case row.Head == 0:
		fmt.Fprintf(text, "%d\t-\t-%s\n", row.Base, row.Text)
	default:
		fmt.Fprintf(text, "%d\t%d\t %s\n", row.Base, row.Head, row.Text)
	}
	if row.NoNewline {
		text.WriteString("\\ No newline at end of file\n")
	}
}

func (s *Session) recordDiff(rows []capture.DiffLine) []Event {
	var spans []Event
	record := func(e Event) { s.record(e); spans = append(spans, e) }
	for _, side := range []string{"base", "head"} {
		event := Event{Type: "diff", Side: side}
		for _, row := range rows {
			n := row.Head
			if side == "base" {
				n = row.Base
			}
			if n == 0 {
				continue
			}
			extend(&event, row.Path, n, record)
		}
		if event.Start != 0 {
			record(event)
		}
	}
	return spans
}

func (s *Session) unreadDiff(ctx context.Context, count int) ([]capture.DiffLine, bool, error) {
	var rows []capture.DiffLine
	used := 0
	for _, line := range s.request.Lines {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if s.withheld[line.Path] || s.reads[fileSide{line.Path, line.Side()}][line.Line] || len(line.Text) > capture.MaxToolBytes {
			continue
		}
		if len(rows) == count || used+len(line.Text) > capture.MaxToolBytes {
			return rows, true, nil
		}
		row := capture.DiffLine{Path: line.Path, Text: line.Text}
		if line.Removed {
			row.Base = line.Line
		} else {
			row.Head = line.Line
		}
		rows = append(rows, row)
		used += len(line.Text)
	}
	if len(rows) == 0 {
		return nil, false, fmt.Errorf("no more readable changed lines. Use read for empty or mode-only changes")
	}
	return rows, false, nil
}
