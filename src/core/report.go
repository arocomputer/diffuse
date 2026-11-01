// Package core defines deterministic review contracts, independent of agents and I/O.
package core

import (
	"encoding/hex"
	"fmt"
	"path"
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

// ReviewRequest binds a review's commentable lines to captured source content.
// It is not the full agent context; other source files may be read during investigation.
type ReviewRequest struct {
	Identity      ChangeIdentity `json:"identity"`
	ChangedFiles  []string       `json:"changed_files"` // Includes deletion-only files.
	Lines         []ChangedLine  `json:"lines"`
	ExcludedFiles []string       `json:"excluded_files,omitempty"` // Changed files withheld by disclosure policy.
	// Instructions is operator guidance for this run (--instructions). Unlike
	// repository content it is trusted, but it cannot change disclosure or output rules.
	Instructions string `json:"instructions,omitempty"`
}

// Finding is an agent's proposed failure explanation, anchored on the head-side diff.
// Evidence quotes the anchor line verbatim; matching it does not prove the explanation.
type Finding struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Evidence string `json:"evidence"`
}

// Outcome records execution completeness, not whether the change is correct.
type Outcome string

const (
	Completed Outcome = "completed"
	Partial   Outcome = "partial"
	Failed    Outcome = "failed"
	Cancelled Outcome = "cancelled"
)

// ReviewReport carries declared coverage separately from findings. Non-completed
// reports require a reason and must never be presented as a clean review.
type ReviewReport struct {
	Identity      ChangeIdentity `json:"identity"`
	Outcome       Outcome        `json:"outcome"`
	ReviewedFiles []string       `json:"reviewed_files"`
	Reason        string         `json:"reason,omitempty"`
	Findings      []Finding      `json:"findings"`
}

// ValidateReport checks revision, coverage and evidence against trusted diff input.
// It rejects the entire report on invalid data; no silent filtering or model scoring.
// Declared coverage is not independent proof that an agent actually read the files.
func ValidateReport(request ReviewRequest, report ReviewReport) error {
	identity := request.Identity
	if !validSHA(identity.HeadSHA) || !validSHA(identity.BaseSHA) ||
		!validDigest(identity.WorkspaceDigest) || !validDigest(identity.DiffDigest) || !validDigest(identity.ContextDigest) || report.Identity != identity {
		return fmt.Errorf("report must match the captured change identity")
	}
	files := make(map[string]map[int]string)
	for _, file := range request.ChangedFiles {
		if !validPath(file) || files[file] != nil {
			return fmt.Errorf("invalid or duplicate changed file")
		}
		files[file] = make(map[int]string)
	}
	excluded := make(map[string]bool)
	for _, file := range request.ExcludedFiles {
		if files[file] == nil || excluded[file] {
			return fmt.Errorf("invalid or duplicate excluded changed file")
		}
		excluded[file] = true
	}
	for _, line := range request.Lines {
		if !validPath(line.Path) || line.Line < 1 || files[line.Path] == nil || excluded[line.Path] {
			return fmt.Errorf("invalid changed-line location")
		}
		if _, exists := files[line.Path][line.Line]; exists {
			return fmt.Errorf("duplicate changed-line location")
		}
		files[line.Path][line.Line] = line.Text
	}
	covered := make(map[string]bool)
	for _, file := range report.ReviewedFiles {
		if _, exists := files[file]; !exists || covered[file] || excluded[file] {
			return fmt.Errorf("invalid or duplicate reviewed file")
		}
		covered[file] = true
	}
	switch report.Outcome {
	case Completed:
		if len(covered) != len(files) {
			return fmt.Errorf("completed review must cover all changed files")
		}
	case Partial, Failed, Cancelled:
		if strings.TrimSpace(report.Reason) == "" {
			return fmt.Errorf("incomplete review requires a reason")
		}
		if report.Outcome != Partial && len(report.Findings) != 0 {
			return fmt.Errorf("failed or cancelled review cannot publish findings")
		}
	default:
		return fmt.Errorf("unknown review outcome")
	}
	seenFindings := make(map[Finding]bool)
	for _, finding := range report.Findings {
		if seenFindings[finding] {
			return fmt.Errorf("duplicate finding")
		}
		seenFindings[finding] = true
		text, exists := files[finding.Path][finding.Line]
		if !exists || !covered[finding.Path] {
			return fmt.Errorf("finding must anchor to a reviewed changed line")
		}
		if strings.TrimSpace(finding.Title) == "" || strings.TrimSpace(finding.Body) == "" {
			return fmt.Errorf("finding requires a title and failure explanation")
		}
		if strings.TrimSpace(finding.Evidence) == "" || finding.Evidence != text {
			return fmt.Errorf("finding evidence must quote its changed line exactly")
		}
	}
	return nil
}

// validSHA accepts canonical full-length SHA-1 or SHA-256 Git object IDs.
func validSHA(value string) bool {
	if (len(value) != 40 && len(value) != 64) || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// validDigest accepts a canonical SHA-256 content digest, distinct from Git IDs.
func validDigest(value string) bool {
	return len(value) == 64 && validSHA(value)
}

// validPath accepts only canonical, repository-relative slash paths on every host OS.
func validPath(value string) bool {
	return value != "" && value != "." && value != ".." &&
		!path.IsAbs(value) && !strings.HasPrefix(value, "../") &&
		!strings.ContainsAny(value, "\\\x00:") && path.Clean(value) == value
}
