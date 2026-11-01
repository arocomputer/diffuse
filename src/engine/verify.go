package engine

import (
	"context"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/workspace"
)

const (
	// maxVerified bounds the extra investigations one review may spend; findings
	// beyond it are kept and counted as unverified.
	maxVerified = 10
	// lineTolerance is how far a re-found defect may sit from the original anchor.
	lineTolerance = 3
)

// Verification summarizes an agreement check. Unverified findings were kept
// because the check could not run or did not finish; failure is not rejection.
type Verification struct {
	Checked    int `json:"checked"`
	Confirmed  int `json:"confirmed"`
	Rejected   int `json:"rejected"`
	Unverified int `json:"unverified"`
}

// Verify drops findings that a second, independent investigation does not
// reproduce. For each candidate it re-reviews only that finding's file, with the
// same investigator but a fresh run that is told nothing about the candidate, and
// keeps the finding only if that run independently reports a finding in the same
// file within a few lines. A verifier that fails, is partial or is cancelled leaves
// the finding in place as unverified. Results that are not completed or partial
// reports with findings are returned unchanged.
func (p *Prepared) Verify(ctx context.Context, client Investigator, result ReviewResult) ReviewResult {
	report := result.Report
	if client == nil || (report.Outcome != core.Completed && report.Outcome != core.Partial) || len(report.Findings) == 0 {
		return result
	}
	summary := &Verification{}
	var kept []core.Finding
	for index, finding := range report.Findings {
		if index >= maxVerified || ctx.Err() != nil {
			summary.Unverified++
			kept = append(kept, finding)
			continue
		}
		summary.Checked++
		narrowed := p.Request()
		narrowed.ChangedFiles = []string{finding.Path}
		narrowed.ExcludedFiles = nil
		narrowed.Lines = nil
		for _, line := range p.Request().Lines {
			if line.Path == finding.Path {
				narrowed.Lines = append(narrowed.Lines, line)
			}
		}
		second := client.Run(ctx, narrowed, workspace.NewSource(p.snapshot), p.Exclusions())
		result.Stats = runner.AddStats(result.Stats, second.Stats)
		switch confirmed, decided := agrees(narrowed, second.Report, finding); {
		case !decided:
			summary.Unverified++
			kept = append(kept, finding)
		case confirmed:
			summary.Confirmed++
			kept = append(kept, finding)
		default:
			summary.Rejected++
		}
	}
	report.Findings = kept
	if report.Findings == nil {
		report.Findings = []core.Finding{}
	}
	result.Report, result.Verification = report, summary
	return result
}

// agrees reports whether the second review found the defect again. decided is
// false when the second review cannot support a verdict.
func agrees(request core.ReviewRequest, second core.ReviewReport, original core.Finding) (confirmed, decided bool) {
	if second.Outcome != core.Completed || core.ValidateReport(request, second) != nil {
		return false, false
	}
	for _, found := range second.Findings {
		if found.Path == original.Path && found.Line >= original.Line-lineTolerance && found.Line <= original.Line+lineTolerance {
			return true, true
		}
	}
	return false, true
}
