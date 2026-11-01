package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

// stubInvestigator stands in for any reviewer: it records what source it was given and
// returns a fixed report, so the engine's filtering and validation are tested alone.
type stubInvestigator struct {
	seen   []string
	report func(core.ReviewRequest) core.ReviewReport
}

func (s *stubInvestigator) Profile() Profile { return Profile{Adapter: "stub"} }
func (s *stubInvestigator) Close()           {}
func (s *stubInvestigator) Run(ctx context.Context, request core.ReviewRequest, source *workspace.Source, exclusions []workspace.Exclusion) Result {
	for _, entry := range source.Manifest() {
		for _, side := range []string{"base", "head"} {
			if read, err := source.Read(ctx, side, entry.Path, 1, 50); err == nil {
				for _, line := range read.Lines {
					s.seen = append(s.seen, line.Text)
				}
			}
		}
	}
	return Result{Report: s.report(request), Stats: Stats{Requests: 1}}
}

func TestSharedReviewFiltersSourceAndValidatesResult(t *testing.T) {
	directory := preparationFixture(t)
	reviewer := &stubInvestigator{report: func(request core.ReviewRequest) core.ReviewReport {
		return core.ReviewReport{Identity: request.Identity, Outcome: core.Partial, Reason: "Sensitive source excluded", ReviewedFiles: []string{"code.go"}, Findings: []core.Finding{{Path: "code.go", Line: 1, Title: "Example defect", Body: "Example triggering conditions", Evidence: "admitted"}}}
	}}
	result, err := Review(context.Background(), directory, Preparation{Capture: workspace.Options{Base: "HEAD"}}, reviewer)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(reviewer.seen, "\n"), "secret") {
		t.Fatal("excluded source reached the reviewer")
	}
	if result.Report.Outcome != core.Partial || len(result.Report.Findings) != 1 || len(result.Exclusions) != 1 || result.Stats.Requests != 1 {
		t.Fatal("shared review did not run correctly", result)
	}
}
