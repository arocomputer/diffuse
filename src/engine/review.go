package engine

import (
	"context"
	"fmt"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/workspace"
)

// ReviewResult combines validated execution output and all visible exclusions.
// No full source trees, provider transcript or credential is stored in this value.
type ReviewResult struct {
	runner.Result
	Exclusions []workspace.Exclusion `json:"exclusions"`
}

// Review executes the shared local workflow.
// Preparation failures return errors; model failures have terminal reports.
// The supplied client must be constructed from operator-owned configuration.
func Review(ctx context.Context, directory string, preparation Preparation, client *runner.Client) (ReviewResult, error) {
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
func (p *Prepared) Review(ctx context.Context, client *runner.Client) ReviewResult {
	result := ReviewResult{Exclusions: p.Exclusions()}
	fail := func(reason string) ReviewResult {
		result.Report = core.ReviewReport{Identity: p.snapshot.Request.Identity, Outcome: core.Failed, Reason: reason}
		if ctx.Err() != nil {
			result.Report.Outcome, result.Report.Reason = core.Cancelled, "Review cancelled"
		}
		return result
	}
	if client == nil {
		return fail("An explicit model client is required")
	}
	result.Profile = client.Profile()
	result.Result = client.Run(ctx, p.Request(), workspace.NewSource(p.snapshot), result.Exclusions)
	if err := p.Validate(result.Report); err != nil {
		return fail("Review result failed report validation")
	}
	if ctx.Err() != nil {
		return fail("Review cancelled")
	}
	return result
}
