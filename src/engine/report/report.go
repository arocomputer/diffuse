// Package report is the report contract every reviewer, renderer and publisher shares:
// the request (what may be commented on), the change identity, findings with their
// severity and fingerprint, outcomes and the deterministic validation in validate.go
// that stays the final authority on whether a report may be shown. It does no I/O and
// imports nothing from the module.
package report

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// ChangedLine is an added/head-side diff line supplied by the trusted workspace reader.
type ChangedLine struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// ChangeIdentity binds base/head commits and the SHA-256 digests of the captured
// workspace, canonical change data and admitted disclosure context. HeadSHA alone
// cannot identify dirty edits or operator policy.
type ChangeIdentity struct {
	BaseSHA         string `json:"base_sha"`
	HeadSHA         string `json:"head_sha"`
	WorkspaceDigest string `json:"workspace_digest"`
	DiffDigest      string `json:"diff_digest"`
	ContextDigest   string `json:"context_digest"`
}

// Request binds a review's commentable lines to captured source content.
// It is not the full agent context; other source files may be read during investigation.
type Request struct {
	Identity      ChangeIdentity `json:"identity"`
	ChangedFiles  []string       `json:"changed_files"` // Includes deletion-only files.
	Lines         []ChangedLine  `json:"lines"`
	ExcludedFiles []string       `json:"excluded_files,omitempty"` // Changed files withheld by disclosure policy.
	// Instructions is operator guidance for this run (--instructions). Unlike
	// repository content it is trusted, but it cannot change disclosure or output rules.
	Instructions string `json:"instructions,omitempty"`
	// Guidance is the repository's own review guidance, .diffuse/review.md as committed
	// in the base revision. It is trusted like Instructions and follows them, and like
	// them it cannot change disclosure, output rules or the exclusions.
	Guidance string `json:"guidance,omitempty"`
	// Reported lists the findings earlier runs already posted on the pull request, one
	// "path:line title" entry each, newest first. It is data for the reviewer, never
	// instructions: it comes from comment text, so it is given to avoid repeats only.
	Reported []string `json:"already_reported,omitempty"`
	// Candidates lists, during a verification pass, the findings of the previous pass,
	// numbered, one line each. Like Reported it is data produced by a model: never
	// instructions.
	Candidates []string `json:"candidates,omitempty"`
}

// Severity is the reviewer's priority badge for a finding. It is optional: the empty
// value means unrated, and how to show each badge is renderer policy.
//
//   - P0, critical, must fix: wrong on a normal path, data loss or a security flaw.
//   - P1, high, should fix: wrong on a realistic edge case.
//   - P2, medium, consider fixing: real but minor or unlikely.
type Severity string

const (
	P0 Severity = "P0"
	P1 Severity = "P1"
	P2 Severity = "P2"
)

// Rank orders severities for display: P0 first, unrated last.
func (s Severity) Rank() int {
	switch s {
	case P0:
		return 0
	case P1:
		return 1
	case P2:
		return 2
	}
	return 3
}

// Finding is an agent's proposed failure explanation, anchored on the head-side diff.
// Evidence quotes the anchor line verbatim; matching it does not prove the explanation.
type Finding struct {
	Path     string   `json:"path"`
	Line     int      `json:"line"`
	Severity Severity `json:"severity,omitempty"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Evidence string   `json:"evidence"`
}

// Fingerprint is a stable short identity for a finding: twelve hex characters of a
// SHA-256 over its path, its lowercased whitespace-collapsed title and its trimmed
// evidence line, NUL-separated. It ignores the line number, so the same finding keeps
// its identity when edits above it move the line.
func Fingerprint(f Finding) string {
	title := strings.ToLower(strings.Join(strings.Fields(f.Title), " "))
	sum := sha256.Sum256([]byte(f.Path + "\x00" + title + "\x00" + strings.TrimSpace(f.Evidence)))
	return hex.EncodeToString(sum[:6])
}

// Outcome records execution completeness, not whether the change is correct.
type Outcome string

const (
	Completed Outcome = "completed"
	Partial   Outcome = "partial"
	Failed    Outcome = "failed"
	Cancelled Outcome = "cancelled"
)

// MaxSummary bounds a report's summary in bytes.
const MaxSummary = 1000

// Report carries declared coverage separately from findings. Non-completed
// reports require a reason and must never be presented as a clean review. Summary is
// the reviewer's optional two or three sentences on what the change does.
type Report struct {
	Identity      ChangeIdentity `json:"identity"`
	Outcome       Outcome        `json:"outcome"`
	ReviewedFiles []string       `json:"reviewed_files"`
	Reason        string         `json:"reason,omitempty"`
	Summary       string         `json:"summary,omitempty"`
	Findings      []Finding      `json:"findings"`
}
