package capture

import (
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Excerpts holds local patch windows by path and signed line (negative for base).
type Excerpts map[string]map[int][]DiffLine

// For returns the window only when its anchor still matches the finding.
func (e Excerpts) For(f report.Finding) []DiffLine {
	line := f.Line
	if f.Removed {
		line = -line
	}
	rows := e[f.Path][line]
	for _, row := range rows {
		if row.Head-row.Base == line && (row.Head == 0 || row.Base == 0) && row.Text == f.Evidence {
			return rows
		}
	}
	return nil
}

// Excerpts visits each admitted patch once. Keep at most three neighbors on
// each side within a hunk and never retain a whole patch through a substring.
func (s Snapshot) Excerpts(findings []report.Finding) Excerpts {
	if len(findings) == 0 {
		return nil
	}
	windows := make(Excerpts)
	for _, f := range findings {
		if windows[f.Path] == nil {
			windows[f.Path] = make(map[int][]DiffLine)
		}
		line := f.Line
		if f.Removed {
			line = -line
		}
		windows[f.Path][line] = nil
	}
	for path, wanted := range windows {
		var before []DiffLine
		remaining := map[int]int{}
		left := len(wanted)
		err := walkDiff(s.Diffs[path], func(row DiffLine) bool {
			if row.HunkStart {
				before = nil
				clear(remaining)
			}
			for line := range remaining {
				wanted[line] = append(wanted[line], row)
				remaining[line]--
				if remaining[line] == 0 {
					delete(remaining, line)
				}
			}
			line := row.Head - row.Base
			if _, ok := wanted[line]; ok && (row.Head == 0 || row.Base == 0) {
				wanted[line] = append(append(make([]DiffLine, 0, 7), before...), row)
				remaining[line] = 3
				left--
			}
			if len(before) == 3 {
				copy(before, before[1:])
				before = before[:2]
			}
			before = append(before, row)
			return left > 0 || len(remaining) > 0
		})
		if err != nil {
			delete(windows, path)
			continue
		}
		for line, rows := range wanted {
			for i := range rows {
				if len(rows[i].Text) > clippedLineBytes {
					delete(wanted, line)
					break
				}
				rows[i].Text = strings.Clone(rows[i].Text)
			}
		}
	}
	return windows
}
