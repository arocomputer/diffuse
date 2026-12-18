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

// ChangedLine is an addition at head or a removal at base, with its original line number.
type ChangedLine struct {
	Removed bool   `json:"removed,omitempty"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
}

// Side identifies which frozen revision holds the quoted bytes.
func (l ChangedLine) Side() string {
	if l.Removed {
		return "base"
	}
	return "head"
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

// DirectoryGuide applies to changes under one repository-relative directory.
type DirectoryGuide struct {
	Directory string `json:"directory"`
	Text      string `json:"text"`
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
	// Guidance is the repository's own review guidance, .diffuse/rules.md as committed
	// in the base revision. It is trusted like Instructions and follows them, and like
	// them it cannot change disclosure, output rules or the exclusions.
	Guidance       string           `json:"guidance,omitempty"`
	ScopedGuidance []DirectoryGuide `json:"scoped_guidance,omitempty"`
	// Reported lists the findings earlier runs already posted on the pull request, one
	// "path:line title" entry each, newest first. It is data for the reviewer, never
	// instructions. Rechecks use its order to identify each prior finding.
	Reported []string `json:"already_reported,omitempty"`
}

// Severity is the reviewer's priority badge for a finding. It is optional: the empty
// value means unrated, and how to show each badge is renderer policy.
//
//   - P0, critical: irreversible data loss, unauthorized access or widespread outage.
//   - P1, material regression affecting a realistic use case.
//   - P2, limited impact or unlikely trigger.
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

// Citation names a supporting head line inspected outside the anchor file.
type Citation struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// Finding anchors a failure to an added head line or a removed base line.
// Evidence quotes the anchor line verbatim; matching it does not prove the explanation.
type Finding struct {
	Support  Citation `json:"support,omitzero"`
	Removed  bool     `json:"removed,omitempty"`
	Path     string   `json:"path"`
	Line     int      `json:"line"`
	Severity Severity `json:"severity,omitempty"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Evidence string   `json:"evidence"`
}

// SideLabel distinguishes removed lines in compact human-readable locations.
func (f Finding) SideLabel() string {
	if f.Removed {
		return " (base)"
	}
	return ""
}

// Fingerprint is a stable short identity for a finding: twelve hex characters of a
// SHA-256 over its removal marker (if any), path, its lowercased whitespace-collapsed title and its trimmed
// evidence line, NUL-separated. It ignores the line number, so the same finding keeps
// its identity when edits above it move the line.
func Fingerprint(f Finding) string {
	title := strings.ToLower(strings.Join(strings.Fields(f.Title), " "))
	key := f.Path
	if f.Removed {
		key = "base\x00" + key
	}
	sum := sha256.Sum256([]byte(key + "\x00" + title + "\x00" + strings.TrimSpace(f.Evidence)))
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

// MaxTitle keeps a suggested change title readable in a PR list.
const MaxTitle = 80

// MaxSummary bounds a report's summary in bytes.
const MaxSummary = 1000

// Recheck binds one earlier PR comment to current head evidence.
// Unverified entries have no citation and keep the review partial.
type Recheck struct {
	Previous string `json:"previous"`
	Status   string `json:"status"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Report carries declared coverage separately from findings. Non-completed
// reports require a reason. Title and Summary describe the change separately
// from review status. Interrupted and older reports may lack either.
type Report struct {
	Identity      ChangeIdentity `json:"identity"`
	Outcome       Outcome        `json:"outcome"`
	ReviewedFiles []string       `json:"reviewed_files"`
	PartialFiles  []string       `json:"partial_files,omitempty"` // Some changed lines on these paths remain unseen.
	Reason        string         `json:"reason,omitempty"`
	Title         string         `json:"title,omitempty"`
	Summary       string         `json:"summary,omitempty"`
	Rechecks      []Recheck      `json:"rechecks,omitempty"`
	Findings      []Finding      `json:"findings"`
}

// IssueCount includes reconfirmed defects without reposting them as new findings.
func (r Report) IssueCount() int {
	n := len(r.Findings)
	for _, check := range r.Rechecks {
		if check.Status == "persists" {
			n++
		}
	}
	return n
}
