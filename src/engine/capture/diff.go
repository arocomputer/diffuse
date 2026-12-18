package capture

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

var hunk = regexp.MustCompile(`^@@ -([0-9]+)(?:,[0-9]+)? \+([0-9]+)(?:,[0-9]+)? @@`)

// DiffLine maps one patch row to its original line numbers. Zero means absent.
type DiffLine struct {
	Path                 string
	Base, Head           int
	HunkStart, NoNewline bool
	Text                 string
}

func walkDiff(patch string, visit func(DiffLine) bool) error {
	var base, head int
	active, first := false, false
	for patch != "" {
		raw, rest, _ := strings.Cut(patch, "\n")
		patch = rest
		if m := hunk.FindStringSubmatch(raw); m != nil {
			var err error
			base, err = strconv.Atoi(m[1])
			if err != nil {
				return err
			}
			head, err = strconv.Atoi(m[2])
			if err != nil {
				return err
			}
			active, first = true, true
			continue
		}
		if !active || raw == "" || raw[0] == '\\' {
			continue
		}
		row := DiffLine{Base: base, Head: head, Text: raw[1:], HunkStart: first, NoNewline: strings.HasPrefix(patch, "\\")}
		first = false
		switch raw[0] {
		case '+':
			row.Base = 0
			head++
		case '-':
			row.Head = 0
			base++
		case ' ':
			base++
			head++
		default:
			return fmt.Errorf("invalid diff row")
		}
		if !visit(row) {
			break
		}
	}
	return nil
}

func changedLines(name string, patch []byte) ([]report.ChangedLine, error) {
	var result []report.ChangedLine
	err := walkDiff(string(patch), func(row DiffLine) bool {
		if row.Base == 0 || row.Head == 0 {
			result = append(result, report.ChangedLine{Path: name, Line: max(row.Base, row.Head), Removed: row.Head == 0, Text: row.Text})
		}
		return true
	})
	return result, err
}

// Patch returns complete rows. Resume at start+len(rows) when more remain.
func (s *Source) Patch(ctx context.Context, name string, start, count int) ([]DiffLine, bool, error) {
	patch, ok := s.diffs[name]
	if !ok || !safePath(name) {
		return nil, false, fmt.Errorf("no admitted text diff for this path; use read for empty or mode-only changes")
	}
	if start < 1 || count < 1 || count > 200 {
		return nil, false, fmt.Errorf("start must be positive and count between 1 and 200")
	}
	var rows []DiffLine
	index, used := 0, 0
	more := false
	err := walkDiff(patch, func(row DiffLine) bool {
		index++
		if ctx.Err() != nil {
			return false
		}
		if index < start {
			return true
		}
		if len(rows) == count || used+len(row.Text) > MaxToolBytes {
			more = true
			return false
		}
		row.Path = name
		rows = append(rows, row)
		used += len(row.Text)
		return true
	})
	if err != nil {
		return nil, false, err
	}
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if len(rows) == 0 {
		if more {
			return nil, false, fmt.Errorf("diff row exceeds byte limit; continue at start=%d", start+1)
		}
		return nil, false, fmt.Errorf("start is beyond the diff")
	}
	return rows, more, nil
}

// unifiedDiff replaces Git's temporary paths with repository paths while preserving the hunks.
func unifiedDiff(name string, inBase, inHead bool, patch []byte) string {
	before, after := "a/"+name, "b/"+name
	if !inBase {
		before = "/dev/null"
	}
	if !inHead {
		after = "/dev/null"
	}
	hunks := string(patch)
	if i := strings.Index(hunks, "\n@@"); i >= 0 {
		hunks = hunks[i+1:]
	}
	return "--- " + before + "\n+++ " + after + "\n" + hunks
}
