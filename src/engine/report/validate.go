// Validation: the final authority on whether a report may be shown.

package report

import (
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidTitle accepts a single visible line without terminal controls.
func ValidTitle(text string, limit int) bool {
	return strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= limit &&
		!strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' })
}

// Validate checks revision, coverage and evidence against trusted diff input.
// It rejects the entire report on invalid data; no silent filtering or model scoring.
// Declared coverage is not independent proof that an agent actually read the files.
func Validate(request Request, report Report) error {
	identity := request.Identity
	if !validSHA(identity.HeadSHA) || !validSHA(identity.BaseSHA) ||
		!validDigest(identity.WorkspaceDigest) || !validDigest(identity.DiffDigest) || !validDigest(identity.ContextDigest) || report.Identity != identity {
		return fmt.Errorf("report must match the captured change identity")
	}
	type anchor struct {
		removed bool
		line    int
	}
	files := make(map[string]map[anchor]string)
	for _, file := range request.ChangedFiles {
		if !validPath(file) || files[file] != nil {
			return fmt.Errorf("invalid or duplicate changed file")
		}
		files[file] = make(map[anchor]string)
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
		if _, exists := files[line.Path][anchor{line.Removed, line.Line}]; exists {
			return fmt.Errorf("duplicate changed-line location")
		}
		files[line.Path][anchor{line.Removed, line.Line}] = line.Text
	}
	covered := make(map[string]bool)
	for _, file := range report.ReviewedFiles {
		if _, exists := files[file]; !exists || covered[file] || excluded[file] {
			return fmt.Errorf("invalid or duplicate reviewed file")
		}
		covered[file] = true
	}
	for _, file := range report.PartialFiles {
		if report.Outcome != Partial || files[file] == nil || covered[file] || excluded[file] {
			return fmt.Errorf("invalid partial file coverage")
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
	if report.Title != "" && !ValidTitle(report.Title, MaxTitle) {
		return fmt.Errorf("invalid change title")
	}
	if len(report.Summary) > MaxSummary {
		return fmt.Errorf("summary must be at most %d bytes", MaxSummary)
	}
	if report.Outcome == Completed || report.Outcome == Partial {
		if len(report.Rechecks) != len(request.Reported) {
			return fmt.Errorf("missing prior finding assessments")
		}
	} else if len(report.Rechecks) != 0 {
		return fmt.Errorf("failed review cannot publish rechecks")
	}
	for i, check := range report.Rechecks {
		if check.Previous != request.Reported[i] {
			return fmt.Errorf("recheck does not match prior finding")
		}
		if report.Outcome == Partial && check == (Recheck{Previous: check.Previous, Status: "unverified"}) {
			continue
		}
		if (check.Status != "fixed" && check.Status != "persists") || !validPath(check.Path) || excluded[check.Path] || check.Line < 1 || strings.TrimSpace(check.Evidence) == "" || strings.TrimSpace(check.Reason) == "" || len(check.Reason) > 500 {
			return fmt.Errorf("invalid prior finding assessment")
		}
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
		if ref := finding.Support; ref != (Citation{}) && (!validPath(ref.Path) || ref.Line < 1 || ref.Path == finding.Path || excluded[ref.Path]) {
			return fmt.Errorf("invalid supporting location")
		}
		text, exists := files[finding.Path][anchor{finding.Removed, finding.Line}]
		if !exists || !covered[finding.Path] {
			return fmt.Errorf("finding must anchor to a reviewed changed line")
		}
		if !ValidTitle(finding.Title, 120) || strings.TrimSpace(finding.Body) == "" {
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
