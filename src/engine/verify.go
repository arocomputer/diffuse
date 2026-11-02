package engine

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// The verification pass: the same reviewer runs a second time over the same change,
// told the first pass's findings as a numbered list and asked to refute them. Only a
// candidate it reports again, under its number and at the same path and line, stays
// visible; the rest are saved as unconfirmed.

// maxCandidateBytes bounds the candidate list given to the verifier; candidates that
// do not fit are kept as the first pass reported them, since the verifier never saw
// them. maxCandidateBody cuts each explanation so one cannot crowd the others out.
const (
	maxCandidateBytes = 4 << 10
	maxCandidateBody  = 500
)

// candidateNumber opens the title of a confirmed finding: the candidate's number in
// square brackets, as the verification brief asks.
var candidateNumber = regexp.MustCompile(`^\s*\[([0-9]+)\]`)

// Verification is the second pass over the first pass's findings when verify was on;
// a result without it was not verified. Unconfirmed are the findings the verifier did
// not report again, with its Summary; they stay in the saved record and are never
// shown as findings. Failed says why the pass did not conclude (the verifier failed,
// did not reach an accepted finish, or finished partial without reading a candidate's
// file); the first pass's findings then stand as they were, so nothing is dropped on
// a failure. A pass cancelled midway cancels the whole review instead.
type Verification struct {
	Unconfirmed []report.Finding `json:"unconfirmed"`
	Summary     string           `json:"summary,omitempty"`
	Failed      string           `json:"failed,omitempty"`
}

// Verify re-checks result's findings with a second run of client over the same
// admitted change, its request instructions extended by brief (the verification
// brief, share.Verify) and the candidates numbered, most severe first. A candidate
// the second pass reports again under its number (the title opens with "[N]") at the
// same path and line is kept as the first pass worded it; one it does not is moved to
// Unconfirmed. A finding of the second pass whose number is missing, out of range,
// shared with another of its findings, or at another path or line matches no
// candidate and is ignored. Candidates are dropped only from a Concluded second pass;
// an unfinished one decides nothing. Both passes' statistics are summed. A first pass
// with no findings is not re-run, one that failed or was cancelled is marked not
// verified, and a cancellation during the second pass cancels the review as one
// during the first does.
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
	lines, numbered := candidates(first.Findings)
	request.Instructions = strings.TrimSpace(request.Instructions + "\n\n" + strings.TrimSpace(brief))
	request.Candidates = lines
	second := client.Run(ctx, request, capture.NewSource(p.snapshot), p.Exclusions())
	result.Stats = AddStats(result.Stats, second.Stats)
	if second.Log != "" {
		result.Log = strings.TrimRight(result.Log, "\n") + "\n\n# verification pass\n" + second.Log
	}
	if ctx.Err() != nil {
		result.Report = report.Report{Identity: first.Identity, Outcome: report.Cancelled, Reason: "Review cancelled"}
		result.Concluded = false
		verification.Failed = "the verification pass was cancelled"
		return result
	}
	if reason := p.inconclusive(second, first.Findings, numbered); reason != "" {
		verification.Failed = reason
		return result
	}
	confirmed := confirmations(second.Report.Findings, first.Findings, numbered)
	listed := map[int]bool{}
	for _, i := range numbered {
		listed[i] = true
	}
	kept := []report.Finding{}
	for i, finding := range first.Findings {
		if !listed[i] || confirmed[i] {
			kept = append(kept, finding)
		} else {
			verification.Unconfirmed = append(verification.Unconfirmed, finding)
		}
	}
	result.Report.Findings = kept
	verification.Summary = second.Report.Summary
	return result
}

// inconclusive says why the verifier's result cannot decide the candidates, or "" when
// it can: it must validate against the pinned change and be concluded (an accepted
// finish, completed or partial), and a partial one must have reviewed every listed
// candidate's file. An unfinished pass is quoted by its reason when it has one.
func (p *Prepared) inconclusive(second Result, findings []report.Finding, numbered []int) string {
	if err := p.Validate(second.Report); err != nil {
		return "the verifier's report failed validation"
	}
	if !second.Concluded || (second.Report.Outcome != report.Completed && second.Report.Outcome != report.Partial) {
		if second.Report.Reason == "" {
			return "the verifier did not finish"
		}
		return second.Report.Reason
	}
	if second.Report.Outcome == report.Partial {
		reviewed := map[string]bool{}
		for _, path := range second.Report.ReviewedFiles {
			reviewed[path] = true
		}
		for _, i := range numbered {
			if !reviewed[findings[i].Path] {
				return "the verifier did not review " + findings[i].Path + ": " + second.Report.Reason
			}
		}
	}
	return ""
}

// confirmations reads the candidate numbers off the verifier's findings and reports
// which indexes of the first pass's findings they confirm: a number is valid when it
// names a listed candidate and no other finding carries it, and it confirms the
// candidate only at the candidate's own path and line.
func confirmations(reported, findings []report.Finding, numbered []int) map[int]bool {
	uses := map[int]int{}
	for _, finding := range reported {
		uses[number(finding.Title)]++
	}
	confirmed := map[int]bool{}
	for _, finding := range reported {
		n := number(finding.Title)
		if n < 1 || n > len(numbered) || uses[n] != 1 {
			continue
		}
		if candidate := findings[numbered[n-1]]; candidate.Path == finding.Path && candidate.Line == finding.Line {
			confirmed[numbered[n-1]] = true
		}
	}
	return confirmed
}

// number is the candidate number a title opens with, or 0 when it has none.
func number(title string) int {
	match := candidateNumber.FindStringSubmatch(title)
	if match == nil {
		return 0
	}
	n, err := strconv.Atoi(match[1])
	if err != nil {
		return 0
	}
	return n
}

// candidates lists the findings for the verifier as data lines, numbered from 1 and
// most severe first, within maxCandidateBytes, and reports which indexes of findings
// made the list, in list order: candidate N is findings[numbered[N-1]]. Model text is
// folded to one line each, so it cannot open a new paragraph of anything.
func candidates(findings []report.Finding) ([]string, []int) {
	order := make([]int, len(findings))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return findings[order[a]].Severity.Rank() < findings[order[b]].Severity.Rank() })
	var lines []string
	var numbered []int
	size := 0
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
		entry := fmt.Sprintf("%d. %s:%d%s %s — %s", len(numbered)+1, f.Path, f.Line, severity, strings.Join(strings.Fields(f.Title), " "), body)
		if size+len(entry) > maxCandidateBytes {
			break
		}
		size += len(entry)
		lines = append(lines, entry)
		numbered = append(numbered, i)
	}
	return lines, numbered
}
