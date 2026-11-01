package engine

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// The verification pass: the same reviewer runs a second time over the same change,
// told the first pass's findings and asked to refute them. Only a finding it reports
// again at the same path and line stays visible; the rest are saved as unconfirmed.

// maxCandidateBytes bounds the candidate list given to the verifier; candidates that
// do not fit are kept as the first pass reported them, since the verifier never saw
// them. maxCandidateBody cuts each explanation so one cannot crowd the others out.
const (
	maxCandidateBytes = 4 << 10
	maxCandidateBody  = 500
)

// Verification is the second pass over the first pass's findings when verify was on;
// a result without it was not verified. Unconfirmed are the findings the verifier did
// not report again, with its Summary; they stay in the saved record and are never
// shown as findings. Failed says why the pass did not conclude (the verifier failed,
// was cancelled, or finished partial without reading a candidate's file); the first
// pass's findings then stand as they were, so nothing is dropped on a failure.
type Verification struct {
	Unconfirmed []report.Finding `json:"unconfirmed"`
	Summary     string           `json:"summary,omitempty"`
	Failed      string           `json:"failed,omitempty"`
}

// Verify re-checks result's findings with a second run of client over the same
// admitted change, its request instructions extended by brief (the verification
// brief, share.Verify) and the candidates sorted by severity. A candidate the second
// pass reports again at the same path and line is kept as the first pass worded it;
// one it does not is moved to Unconfirmed; a finding it adds matches no candidate and
// is ignored. Both passes' statistics are summed. A first pass with no findings is
// not re-run, and one that failed or was cancelled is marked not verified.
func (p *Prepared) Verify(ctx context.Context, client Investigator, brief string, result ReviewResult) ReviewResult {
	verification := &Verification{Unconfirmed: []report.Finding{}}
	result.Verification = verification
	first := result.Report
	if first.Outcome != report.Completed && first.Outcome != report.Partial {
		verification.Failed = "the review did not complete"
		return result
	}
	if len(first.Findings) == 0 {
		return result
	}
	request := p.Request()
	text, listed := candidates(first.Findings)
	request.Instructions = strings.TrimSpace(request.Instructions + "\n\n" + strings.TrimSpace(brief) + "\n\n" + text)
	second := client.Run(ctx, request, capture.NewSource(p.snapshot), p.Exclusions())
	result.Stats = AddStats(result.Stats, second.Stats)
	if reason := p.inconclusive(ctx, second.Report, first.Findings, listed); reason != "" {
		verification.Failed = reason
		return result
	}
	confirmed := map[string]bool{}
	for _, finding := range second.Report.Findings {
		confirmed[fmt.Sprintf("%s:%d", finding.Path, finding.Line)] = true
	}
	kept := []report.Finding{}
	for i, finding := range first.Findings {
		if !listed[i] || confirmed[fmt.Sprintf("%s:%d", finding.Path, finding.Line)] {
			kept = append(kept, finding)
		} else {
			verification.Unconfirmed = append(verification.Unconfirmed, finding)
		}
	}
	result.Report.Findings = kept
	verification.Summary = second.Report.Summary
	return result
}

// inconclusive says why the verifier's report cannot decide the candidates, or "" when
// it can: it must validate against the pinned change and be completed, or partial
// having reviewed every listed candidate's file. Its reason is quoted when it has one.
func (p *Prepared) inconclusive(ctx context.Context, second report.Report, findings []report.Finding, listed map[int]bool) string {
	if ctx.Err() != nil {
		return "the verification pass was cancelled"
	}
	if err := p.Validate(second); err != nil {
		return "the verifier's report failed validation"
	}
	switch second.Outcome {
	case report.Completed:
		return ""
	case report.Partial:
		reviewed := map[string]bool{}
		for _, path := range second.ReviewedFiles {
			reviewed[path] = true
		}
		for i, finding := range findings {
			if listed[i] && !reviewed[finding.Path] {
				return "the verifier did not review " + finding.Path + ": " + second.Reason
			}
		}
		return ""
	}
	if second.Reason == "" {
		return "the verifier did not finish"
	}
	return second.Reason
}

// candidates lists the findings for the verifier, most severe first, within
// maxCandidateBytes, and reports which indexes of findings made the list.
func candidates(findings []report.Finding) (string, map[int]bool) {
	order := make([]int, len(findings))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return findings[order[a]].Severity.Rank() < findings[order[b]].Severity.Rank() })
	var text strings.Builder
	text.WriteString("Findings of the previous pass:\n")
	listed := map[int]bool{}
	for _, i := range order {
		f := findings[i]
		body := strings.Join(strings.Fields(f.Body), " ")
		if len(body) > maxCandidateBody {
			body = strings.ToValidUTF8(body[:maxCandidateBody], "") + "…"
		}
		severity := ""
		if f.Severity != "" {
			severity = " [" + string(f.Severity) + "]"
		}
		entry := fmt.Sprintf("- %s:%d%s %s\n  %s\n", f.Path, f.Line, severity, strings.TrimSpace(f.Title), body)
		if text.Len()+len(entry) > maxCandidateBytes {
			break
		}
		text.WriteString(entry)
		listed[i] = true
	}
	return text.String(), listed
}
