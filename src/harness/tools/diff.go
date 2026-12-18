package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

var diffDefinition = Definition{
	Name:        "diff",
	Description: "Inspect one changed file, including diffs omitted from the brief. start is the 1-based patch row, count up to 200. Columns are base line, head line, then - deletion, + addition or unchanged context. A dash in a number column means absent. Returned lines count as reads. Follow the next start until complete.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"start":{"type":"integer","minimum":1},"count":{"type":"integer","minimum":1,"maximum":200}},"required":["path","start","count"],"additionalProperties":false}`),
}

// diff renders both coordinates and records only the ranges in this page.
func (s *Session) diff(ctx context.Context, arguments []byte) Result {
	var args struct {
		Path         string
		Start, Count int
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("diff takes path, start and count: %v", err)
	}
	rows, more, err := s.source.Patch(ctx, args.Path, args.Start, args.Count)
	if err != nil {
		return refuse("%v", err)
	}
	var text strings.Builder
	text.WriteString("base\thead\tchange\n")
	for i, row := range rows {
		if row.HunkStart && i > 0 {
			text.WriteString("@@\n")
		}
		switch {
		case row.Base == 0:
			fmt.Fprintf(&text, "-\t%d\t+%s\n", row.Head, row.Text)
		case row.Head == 0:
			fmt.Fprintf(&text, "%d\t-\t-%s\n", row.Base, row.Text)
		default:
			fmt.Fprintf(&text, "%d\t%d\t %s\n", row.Base, row.Head, row.Text)
		}
		if row.NoNewline {
			text.WriteString("\\ No newline at end of file\n")
		}
	}
	for _, side := range []string{"base", "head"} {
		event := Event{Type: "diff", Side: side, Path: args.Path}
		for _, row := range rows {
			n := row.Head
			if side == "base" {
				n = row.Base
			}
			if n == 0 {
				continue
			}
			s.extend(&event, args.Path, n)
		}
		if event.Start != 0 {
			s.record(event)
		}
	}
	if more {
		fmt.Fprintf(&text, "[truncated: continue at start=%d]", args.Start+len(rows))
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n")}
}
