package tools

import (
	"encoding/json"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Event is a local log entry for inspected lines, accepted findings, rechecks or completion.
type Event struct {
	Type string `json:"type"`
	// Start and End are inclusive. Both are zero for an empty file.
	Recording string          `json:"recording,omitempty"`
	Side      string          `json:"side,omitempty"`
	Path      string          `json:"path,omitempty"`
	Start     int             `json:"start,omitempty"`
	End       int             `json:"end,omitempty"`
	Recheck   *report.Recheck `json:"recheck,omitempty"`
	Finding   *report.Finding `json:"finding,omitempty"`
	Outcome   report.Outcome  `json:"outcome,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	Title     string          `json:"title,omitempty"`
	Summary   string          `json:"summary,omitempty"`
}

func (s *Session) write(event Event) {
	if s.events == nil {
		return
	}
	_ = json.NewEncoder(s.events).Encode(event)
}
