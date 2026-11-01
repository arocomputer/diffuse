package share

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Event is one line of a session's event stream: a read that counts toward coverage,
// a command the bash tool ran, an accepted finding, or an accepted finish. The stream
// is written as it happens, so a run that is killed still leaves what it had accepted.
// The diffuse reviewer passes no writer; the planned stdio tool server for the agents
// streams it to a file.
type Event struct {
	// Type is "read", "command", "finding" or "finish".
	Type string `json:"type"`
	// Side, Path, Start and End describe a read: the lines actually returned, none
	// for an empty file.
	Side  string `json:"side,omitempty"`
	Path  string `json:"path,omitempty"`
	Start int    `json:"start,omitempty"`
	End   int    `json:"end,omitempty"`
	// Command is what the bash tool ran, recorded before it runs.
	Command string `json:"command,omitempty"`
	// Finding is the accepted finding, with the true line text as evidence.
	Finding *report.Finding `json:"finding,omitempty"`
	// Outcome, Reason and Summary are what finish recorded.
	Outcome report.Outcome `json:"outcome,omitempty"`
	Reason  string         `json:"reason,omitempty"`
	Summary string         `json:"summary,omitempty"`
}

// ReadEvents decodes an event stream. A final line cut short by a kill is ignored;
// a malformed line before it is an error.
func ReadEvents(r io.Reader) ([]Event, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var events []Event
	lines := bytes.Split(data, []byte("\n"))
	for i, line := range lines {
		if len(line) == 0 {
			continue
		}
		var event Event
		if err := DecodeStrict(line, &event); err != nil {
			if i == len(lines)-1 {
				break
			}
			return nil, fmt.Errorf("event %d is malformed", len(events)+1)
		}
		events = append(events, event)
	}
	return events, nil
}

// write appends one event and flushes it when the writer can. A write failure is not
// reported to the model: the session's own memory stays the authoritative record.
func (s *Session) write(event Event) {
	if s.events == nil {
		return
	}
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	if _, err := s.events.Write(append(data, '\n')); err != nil {
		return
	}
	if flusher, ok := s.events.(interface{ Flush() error }); ok {
		flusher.Flush()
	}
}
