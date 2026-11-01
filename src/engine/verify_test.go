package engine

import (
	"context"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/workspace"
)

// stub is an Investigator whose answers the test scripts, one per call.
type stub struct {
	requests []core.ReviewRequest
	reply    func(request core.ReviewRequest) core.ReviewReport
}

func (s *stub) Profile() runner.Profile { return runner.Profile{} }
func (s *stub) Close()                  {}
func (s *stub) Run(_ context.Context, request core.ReviewRequest, _ *workspace.Source, _ []workspace.Exclusion) runner.Result {
	s.requests = append(s.requests, request)
	return runner.Result{Report: s.reply(request), Stats: runner.Stats{Requests: 1, UsageKnown: true}}
}

func verifyFixture(t *testing.T) (*Prepared, ReviewResult) {
	t.Helper()
	prepared, err := Prepare(context.Background(), preparationFixture(t), Preparation{Capture: workspace.Options{Base: "HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	finding := core.Finding{Path: "code.go", Line: 1, Title: "Defect", Body: "Why", Evidence: "admitted"}
	var result ReviewResult
	result.Report = core.ReviewReport{Identity: prepared.Request().Identity, Outcome: core.Partial, Reason: "Sensitive source excluded", ReviewedFiles: []string{"code.go"}, Findings: []core.Finding{finding}}
	result.Stats = runner.Stats{Requests: 1, UsageKnown: true}
	return prepared, result
}

func answer(request core.ReviewRequest, outcome core.Outcome, findings ...core.Finding) core.ReviewReport {
	return core.ReviewReport{Identity: request.Identity, Outcome: outcome, Reason: map[bool]string{true: "", false: "stopped"}[outcome == core.Completed], ReviewedFiles: request.ChangedFiles, Findings: findings}
}

func TestVerifyKeepsAFindingAnIndependentRunReproduces(t *testing.T) {
	prepared, result := verifyFixture(t)
	// The fixture's first line is the only commentable one, so the verifier anchors there.
	verifier := &stub{reply: func(r core.ReviewRequest) core.ReviewReport {
		return answer(r, core.Completed, core.Finding{Path: "code.go", Line: r.Lines[0].Line, Title: "Same bug", Body: "Again", Evidence: r.Lines[0].Text})
	}}
	verified := prepared.Verify(context.Background(), verifier, result)
	if verified.Verification == nil || verified.Verification.Confirmed != 1 || len(verified.Report.Findings) != 1 || verified.Stats.Requests != 2 {
		t.Fatalf("verification = %+v, findings %d, requests %d", verified.Verification, len(verified.Report.Findings), verified.Stats.Requests)
	}
	narrowed := verifier.requests[0]
	if len(narrowed.ChangedFiles) != 1 || narrowed.ChangedFiles[0] != "code.go" || narrowed.ExcludedFiles != nil {
		t.Fatalf("the verifier was not narrowed to the finding's file: %+v", narrowed)
	}
	if err := prepared.Validate(verified.Report); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyDropsAFindingTheIndependentRunDoesNotReproduce(t *testing.T) {
	prepared, result := verifyFixture(t)
	verifier := &stub{reply: func(r core.ReviewRequest) core.ReviewReport { return answer(r, core.Completed) }}
	verified := prepared.Verify(context.Background(), verifier, result)
	if verified.Verification.Rejected != 1 || len(verified.Report.Findings) != 0 {
		t.Fatalf("verification = %+v, findings %v", verified.Verification, verified.Report.Findings)
	}
	if err := prepared.Validate(verified.Report); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyNeverTreatsAVerifierFailureAsRejection(t *testing.T) {
	prepared, result := verifyFixture(t)
	for name, reply := range map[string]func(core.ReviewRequest) core.ReviewReport{
		"failed":  func(r core.ReviewRequest) core.ReviewReport { return answer(r, core.Failed) },
		"partial": func(r core.ReviewRequest) core.ReviewReport { return answer(r, core.Partial) },
		"invalid": func(r core.ReviewRequest) core.ReviewReport {
			report := answer(r, core.Completed)
			report.ReviewedFiles = nil // completed without coverage fails validation
			return report
		},
	} {
		verified := prepared.Verify(context.Background(), &stub{reply: reply}, result)
		if verified.Verification.Unverified != 1 || len(verified.Report.Findings) != 1 {
			t.Errorf("%s: %+v", name, verified.Verification)
		}
	}
}

func TestVerifyLeavesResultsWithoutFindingsOrCompletionUntouched(t *testing.T) {
	prepared, result := verifyFixture(t)
	never := &stub{reply: func(core.ReviewRequest) core.ReviewReport { t.Fatal("verifier ran"); return core.ReviewReport{} }}
	failed := result
	failed.Report.Outcome, failed.Report.Findings = core.Failed, nil
	if got := prepared.Verify(context.Background(), never, failed); got.Verification != nil {
		t.Fatal("verified a failed review")
	}
	clean := result
	clean.Report.Findings = nil
	if got := prepared.Verify(context.Background(), never, clean); got.Verification != nil {
		t.Fatal("verified a review with no findings")
	}
}

func TestVerifyCapsExtraInvestigations(t *testing.T) {
	prepared, result := verifyFixture(t)
	for i := 0; i < maxVerified+3; i++ {
		finding := result.Report.Findings[0]
		finding.Title = "Defect " + string(rune('A'+i))
		result.Report.Findings = append(result.Report.Findings, finding)
	}
	verifier := &stub{reply: func(r core.ReviewRequest) core.ReviewReport {
		return answer(r, core.Completed, core.Finding{Path: "code.go", Line: 1, Title: "x", Body: "y", Evidence: r.Lines[0].Text})
	}}
	verified := prepared.Verify(context.Background(), verifier, result)
	if len(verifier.requests) != maxVerified || verified.Verification.Unverified != 4 || len(verified.Report.Findings) != maxVerified+4 {
		t.Fatalf("runs %d, verification %+v", len(verifier.requests), verified.Verification)
	}
}
