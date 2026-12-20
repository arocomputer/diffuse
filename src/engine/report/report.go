// Package report defines review inputs and findings and validates them without I/O.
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

// ChangeIdentity distinguishes changes at the same HEAD by their base, working bytes, diff and disclosure policy.
type ChangeIdentity struct {
	BaseSHA         string `json:"base_sha"`
	HeadSHA         string `json:"head_sha"`
	WorkspaceDigest string `json:"workspace_digest"`
	DiffDigest      string `json:"diff_digest"`
	ContextDigest   string `json:"context_digest"`
}

// DirectoryGuide applies to changes under one repository-relative directory.
type DirectoryGuide struct {
	Path      string `json:"path,omitempty"`
	Directory string `json:"directory"`
	Text      string `json:"text"`
}

// Feedback describes a local decision for future changes to one file.
type Feedback struct {
	Path     string `json:"path"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func (f Feedback) Valid() bool {
	return validPath(f.Path) && (f.Decision == "accept" || f.Decision == "dismiss") && len(f.Reason) <= 500 && ValidTitle(f.Reason, 500)
}

// ContextFile points to an admitted document that can be read on demand.
type ContextFile struct {
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
}

// Link identifies a committed read-only context tree or an unavailable request.
type Link struct {
	Repository string `json:"repository"`
	Prefix     string `json:"prefix,omitempty"`
	Head       string `json:"head,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// Request defines the changed lines eligible for findings and the review guidance.
type Request struct {
	GuidancePath  string         `json:"guidance_path,omitempty"`
	Repositories  []string       `json:"repositories,omitempty"`
	ContextFiles  []ContextFile  `json:"context_files,omitempty"`
	Links         []Link         `json:"links,omitempty"`
	CodeMode      bool           `json:"code_mode,omitempty"`
	PersonalPath  string         `json:"personal_path,omitempty"`
	Identity      ChangeIdentity `json:"identity"`
	ChangedFiles  []string       `json:"changed_files"`
	Lines         []ChangedLine  `json:"lines"`
	ExcludedFiles []string       `json:"excluded_files,omitempty"`
	// AgentFiles are the excluded files that only configure coding agents. They don't stop a review from completing.
	AgentFiles []string `json:"agent_files,omitempty"`
	// Instructions supplies operator guidance for this run.
	Instructions string `json:"instructions,omitempty"`
	// Guidance comes from the base revision and cannot override disclosure policy.
	Guidance       string           `json:"guidance,omitempty"`
	ScopedGuidance []DirectoryGuide `json:"scoped_guidance,omitempty"`
	LocalRules     string           `json:"local_rules,omitempty"`
	Feedback       []Feedback       `json:"feedback,omitempty"`
	Site           string           `json:"site,omitempty"`
	VideoBase      string           `json:"video_base,omitempty"`
	Verify         bool             `json:"verify,omitempty"`
	Verifying      bool             `json:"-"`
	// Reported contains untrusted prior findings.
	Reported []string `json:"already_reported,omitempty"`
}

// Severity ranks critical impact (P0), material regressions (P1) and minor issues (P2). Empty means unrated.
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

// Finding quotes the exact added head line or deleted base line behind a reported failure.
type Finding struct {
	Recording string   `json:"recording,omitempty"`
	VideoBase string   `json:"video_base,omitempty"`
	Support   Citation `json:"support,omitzero"`
	Removed   bool     `json:"removed,omitempty"`
	Path      string   `json:"path"`
	Line      int      `json:"line"`
	Severity  Severity `json:"severity,omitempty"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Evidence  string   `json:"evidence"`
}

func (f Finding) SideLabel() string {
	if f.Removed {
		return " (base)"
	}
	return ""
}

// Fingerprint excludes line numbers so moving unchanged evidence does not duplicate a comment.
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

const MaxTitle = 80

const MaxSummary = 1000

// FixedPrefix records that the last local assessment found a fix.
const FixedPrefix = "[previously fixed] "

// Recheck binds one earlier finding to current head evidence.
// Unverified entries have no citation and keep the review partial.
type Recheck struct {
	Previous string `json:"previous"`
	Status   string `json:"status"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Report separates coverage from findings. Interrupted reviews may lack a title or summary.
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

// Open identifies previous defects that still count toward the result.
func (c Recheck) Open() bool { return c.Status == "persists" || c.Status == "regressed" }

// IssueCount includes reconfirmed defects without reposting them as new findings.
func (r Report) IssueCount() int {
	n := len(r.Findings)
	for _, check := range r.Rechecks {
		if check.Open() {
			n++
		}
	}
	return n
}
