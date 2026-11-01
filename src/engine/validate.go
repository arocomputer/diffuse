// Report validation: the final authority on whether a report may be shown, independent
// of agents and I/O.

package engine

import (
	"encoding/hex"
	"fmt"
	"path"
	"strings"
)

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
	if len(report.Summary) > MaxSummary {
		return fmt.Errorf("summary must be at most %d bytes", MaxSummary)
	}
	seenFindings := make(map[Finding]bool)
	for _, finding := range report.Findings {
		if seenFindings[finding] {
			return fmt.Errorf("duplicate finding")
		}
		seenFindings[finding] = true
		switch finding.Severity {
		case "", P0, P1, P2:
		default:
			return fmt.Errorf("finding severity must be P0, P1 or P2")
		}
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
