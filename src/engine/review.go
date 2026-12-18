package engine

import (
	"context"
	"fmt"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// Investigator runs one bounded review. The engine validates the result against
// the captured input before it can be saved or published.
type Investigator interface {
	Profile() Profile
	Run(ctx context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) Result
}

// ReviewResult combines validated execution output, the captured changed files and all
// visible exclusions, so coverage can be stated against the change rather than the
// reviewer's claim alone. ChangedFiles is always written, empty for a change with no
// changed file, and nil only in records saved before it existed.
// No full source trees, provider transcript or credential is stored in this value.
type ReviewResult struct {
	Result
	ChangedFiles []string            `json:"changed_files"`
	Exclusions   []capture.Exclusion `json:"exclusions"`
	Verification *Verification       `json:"verification,omitempty"`
}

// Verification preserves the second-pass details in older saved reviews.
type Verification struct {
	Unconfirmed []report.Finding `json:"unconfirmed"`
	Summary     string           `json:"summary,omitempty"`
	Failed      string           `json:"failed,omitempty"`
}

// Review executes the shared local workflow.
// Preparation failures return errors; model failures have terminal reports.
// The supplied investigator must be constructed from operator-owned configuration.
func Review(ctx context.Context, directory string, preparation Preparation, client Investigator) (ReviewResult, error) {
	if client == nil {
		return ReviewResult{}, fmt.Errorf("an explicit model client is required")
	}
	prepared, err := Prepare(ctx, directory, preparation)
	if err != nil {
		return ReviewResult{}, err
	}
	return prepared.Review(ctx, client), nil
}

// Review investigates only cloned admitted bytes, never host paths, and accepts a
// report only if it validates against the pinned input.
func (p *Prepared) Review(ctx context.Context, client Investigator) ReviewResult {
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
	result.Profile = client.Profile()
	result.Result = client.Run(ctx, p.Request(), capture.NewSource(p.snapshot), result.Exclusions)
	if err := p.Validate(result.Report); err != nil {
		return fail("Review result failed report validation")
	}
	if ctx.Err() != nil {
		return fail("Review cancelled")
	}
	return result
}
