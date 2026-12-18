package tools

import (
	"fmt"
	"slices"

	"github.com/arocomputer/diffuse/src/engine/capture"
)

// record grants evidence only for complete, returned lines. Zero marks an empty file.
func (s *Session) record(event Event) {
	if s.withheld[event.Path] {
		return
	}
	key := fileSide{event.Path, event.Side}
	if s.reads[key] == nil {
		s.reads[key] = map[int]bool{}
	}
	for n := event.Start; n <= event.End; n++ {
		if s.reads[key][n] {
			s.repeated++
		} else {
			s.unique++
		}
		s.reads[key][n] = true
	}
	s.write(event)
}

func extend(span *Event, path string, line int, record func(Event)) {
	if span.Start != 0 && (span.Path != path || span.End+1 != line) {
		record(*span)
		span.Start = 0
	}
	if span.Start == 0 {
		span.Start = line
		span.Path = path
	}
	span.End = line
}

// ChangedFiles returns admitted paths in the order used for review.
func (s *Session) ChangedFiles() []string {
	return slices.Clone(s.changed)
}

// Coverage snapshots the inspections sent in one provider request.
type Coverage struct {
	Reviewed, Partial  []string
	Unique, Repeated   int
	pending            int
	missing            []string
	admitted, findings int
	unread, oversized  int
	emptyIndex         int
	emptySide          string
}

// Ready reports whether all admitted changes and outstanding rechecks have evidence.
func (c Coverage) Ready() bool { return len(c.missing) == 0 && c.pending == 0 }

// Progress recommends a bounded batch without copying repository text into reminders.
func (c Coverage) Progress(available int) string {
	status := fmt.Sprintf("%d of %d admitted changed files fully inspected, %d partly inspected. Accepted new findings: %d.", len(c.Reviewed), c.admitted, len(c.Partial), c.findings)
	if c.pending > 0 {
		status += fmt.Sprintf(" Outstanding rechecks: %d.", c.pending)
	}
	if available < 1 {
		return status
	}
	if c.oversized > 0 {
		status += fmt.Sprintf(" %d lines exceed the byte limit. Finish partial.", c.oversized)
	}
	if c.unread > 0 {
		return status + fmt.Sprintf(` Prioritize the %d unread changed lines. Call diff({"path":"","start":1,"count":200}) %d time(s) in one response for consecutive pages.`, c.unread, min(8, available, (c.unread+diffPageSize-1)/diffPageSize))
	}
	if c.emptyIndex > 0 {
		return status + fmt.Sprintf(" Use read on %s for changed_files entry %d (1-based) with no text hunks.", c.emptySide, c.emptyIndex)
	}
	if c.pending > 0 {
		return status + " Prioritize outstanding rechecks."
	}
	if len(c.missing) == 0 {
		return status + " All admitted changes delivered. Report confirmed failures now and finish together. If a specific fact is missing, batch only those checks. Avoid file surveys."
	}
	return status
}

// Coverage requires all changed lines on their own sides and a read for files without hunks.
func (s *Session) Coverage() Coverage {
	c := Coverage{Reviewed: []string{}, admitted: len(s.changed), findings: len(s.findings), Repeated: s.repeated, Unique: s.unique}
	for _, check := range s.rechecks {
		if check.Status == "unverified" {
			c.pending++
		}
	}
	for i, path := range s.changed {
		before := len(c.missing)
		touched, required := false, false
		for _, side := range []string{"head", "base"} {
			key := fileSide{path, side}
			first := 0
			for n, text := range s.lines[key] {
				required = true
				if s.reads[key][n] {
					touched = true
					continue
				}
				if len(text) > capture.MaxToolBytes {
					c.oversized++
				} else {
					c.unread++
				}
				if first == 0 || n < first {
					first = n
				}
			}
			if first != 0 {
				c.missing = append(c.missing, fmt.Sprintf("%s:%d (%s)", path, first, side))
			}
		}
		if !required {
			side := "head"
			if !s.source.HasHead(path) {
				side = "base"
			}
			if len(s.reads[fileSide{path, side}]) == 0 {
				if c.emptyIndex == 0 {
					c.emptyIndex, c.emptySide = i+1, side
				}
				c.missing = append(c.missing, path)
				continue
			}
		}
		if len(c.missing) == before {
			c.Reviewed = append(c.Reviewed, path)
		} else if touched {
			c.Partial = append(c.Partial, path)
		}
	}
	return c
}
