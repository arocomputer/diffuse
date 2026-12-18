package tools

import (
	"encoding/json"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Event records a source read, accepted finding or finish
// in the session log. Base reads can provide context without adding coverage.
type Event struct {
	// Type is "read", "diff", "search", "finding", "recheck" or "finish".
	Type string `json:"type"`
	// Side, Path, Start and End describe a read: the lines actually returned, none
	// for an empty file.
	Side  string `json:"side,omitempty"`
	Path  string `json:"path,omitempty"`
	Start int    `json:"start,omitempty"`
	End   int    `json:"end,omitempty"`
	// Rechecks and new findings carry the verified source quote.
	Recheck *report.Recheck `json:"recheck,omitempty"`
	Finding *report.Finding `json:"finding,omitempty"`
	// The finish event records the verdict and the description of the patch.
	Outcome report.Outcome `json:"outcome,omitempty"`
	Reason  string         `json:"reason,omitempty"`
	Title   string         `json:"title,omitempty"`
	Summary string         `json:"summary,omitempty"`
}

// write logs accepted evidence locally. In-memory session state is authoritative.
func (s *Session) write(event Event) {
	if s.events == nil {
		return
	}
	_ = json.NewEncoder(s.events).Encode(event)
}
