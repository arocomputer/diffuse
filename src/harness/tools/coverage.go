package tools

import "fmt"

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
		s.reads[key][n] = true
	}
	s.write(event)
}

// extend groups adjacent evidence into one log entry per contiguous range.
func (s *Session) extend(span *Event, path string, line int) {
	if span.Start != 0 && (span.Path != path || span.End+1 != line) {
		s.record(*span)
		span.Start = 0
	}
	if span.Start == 0 {
		span.Start = line
		span.Path = path
	}
	span.End = line
}

// Progress reports aggregate coverage without putting repository text into a reminder.
func (s *Session) Progress() string {
	complete, partial, _ := s.coverage()
	return fmt.Sprintf("%d of %d admitted changed files fully inspected, %d partly inspected. Accepted new findings: %d.", len(complete), len(s.changed), len(partial), len(s.findings))
}

// coverage requires every changed line, including removals inside replacements.
// For a change without text hunks the file itself must still have been opened.
func (s *Session) coverage() (complete, partial, missing []string) {
	complete = []string{}
	for _, path := range s.changed {
		before := len(missing)
		touched, required := false, false
		for _, side := range []string{"head", "base"} {
			key := fileSide{path, side}
			first := 0
			for n := range s.lines[key] {
				required = true
				if s.reads[key][n] {
					touched = true
				} else if first == 0 || n < first {
					first = n
				}
			}
			if first != 0 {
				missing = append(missing, fmt.Sprintf("%s:%d (%s)", path, first, side))
			}
		}
		if !required {
			side := "head"
			if s.deleted[path] {
				side = "base"
			}
			if len(s.reads[fileSide{path, side}]) == 0 {
				missing = append(missing, path)
				continue
			}
		}
		if len(missing) > before {
			if touched {
				partial = append(partial, path)
			}
		} else {
			complete = append(complete, path)
		}
	}
	return
}
