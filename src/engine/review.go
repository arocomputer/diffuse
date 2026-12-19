package engine

import (
	"context"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// Investigator runs a bounded review over admitted source.
type Investigator interface {
	Run(ctx context.Context, request report.Request, source *capture.Source) Result
}

// ReviewResult records the captured scope separately from the reviewer's coverage.
type ReviewResult struct {
	Result
	Excerpts     capture.Excerpts    `json:"-"`
	ChangedFiles []string            `json:"changed_files"`
	Exclusions   []capture.Exclusion `json:"exclusions"`
	Verification *Verification       `json:"verification,omitempty"`
}

// Verification records the independent assessment of each initial finding.
type Verification struct {
	Profile     *Profile         `json:"profile,omitempty"`
	Stats       *Stats           `json:"stats,omitempty"`
	Checks      []report.Recheck `json:"checks,omitempty"`
	Unconfirmed []report.Finding `json:"unconfirmed"`
	Summary     string           `json:"summary,omitempty"`
	Failed      string           `json:"failed,omitempty"`
}

// Review validates the investigator's report against the original captured change.
func (p *Prepared) Review(ctx context.Context, client Investigator) ReviewResult {
	return p.ReviewWithVerifier(ctx, client, client)
}

// ReviewWithVerifier runs the second investigator only for a requested verification with findings.
func (p *Prepared) ReviewWithVerifier(ctx context.Context, client, verifier Investigator) ReviewResult {
	result := ReviewResult{ChangedFiles: append([]string{}, p.snapshot.Request.ChangedFiles...), Exclusions: p.Exclusions()}
	fail := func(reason string) ReviewResult {
		result.Report = report.Report{Identity: p.snapshot.Request.Identity, Outcome: report.Failed, Reason: reason}
		result.Concluded = false
		if ctx.Err() != nil {
			result.Report.Outcome, result.Report.Reason = report.Cancelled, "Review cancelled"
		}
		return result
	}
	if client == nil {
		return fail("An explicit model client is required")
	}
	result.Result = client.Run(ctx, p.Request(), p.Source())
	if err := p.Validate(result.Report); err != nil {
		return fail("Review result failed report validation")
	}
	if p.snapshot.Request.Verify && result.Report.Outcome == report.Completed && len(result.Report.Findings) > 0 {
		p.verify(ctx, verifier, &result)
	}
	if ctx.Err() != nil {
		result.Verification = nil
		return fail("Review cancelled")
	}
	findings := result.Report.Findings
	if v := result.Verification; v != nil {
		findings = append(findings[:len(findings):len(findings)], v.Unconfirmed...)
	}
	for _, link := range p.snapshot.Request.Links {
		if link.Reason != "" && result.Report.Outcome == report.Completed {
			result.Report.Outcome, result.Report.Reason = report.Partial, "Requested repository context was unavailable"
			break
		}
	}
	result.Excerpts = p.snapshot.Excerpts(findings)
	return result
}
