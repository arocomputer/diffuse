package main

import (
	"context"
	"testing"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// stub is an Investigator whose answers the test scripts, one per call.
type stub struct {
	requests []report.Request
	reply    func(request report.Request) report.Report
}

func (s *stub) Profile() engine.Profile { return engine.Profile{} }
func (s *stub) Close()                  {}
func (s *stub) Run(_ context.Context, request report.Request, _ *capture.Source, _ []capture.Exclusion) engine.Result {
	s.requests = append(s.requests, request)
	return engine.Result{Report: s.reply(request), Stats: engine.Stats{Requests: 1, UsageKnown: true}}
}

// verifyFixture prepares a shipped corpus case and a first-pass result with one finding.
func verifyFixture(t *testing.T) (*engine.Prepared, engine.ReviewResult) {
	t.Helper()
	cases, err := Load("../../evals")
	if err != nil {
		t.Fatal(err)
	}
	var c Case
	for _, candidate := range cases {
		if candidate.Name == "defects/page-slice" {
			c = candidate
		}
	}
	dir, base, working, cleanup, err := c.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	prepared, err := engine.Prepare(context.Background(), dir, engine.Preparation{Capture: capture.Options{Base: base, Committed: !working}})
	if err != nil {
		t.Fatal(err)
	}
	line := prepared.Request().Lines[0]
	var result engine.ReviewResult
	result.Report = report.Report{Identity: prepared.Request().Identity, Outcome: report.Completed, ReviewedFiles: prepared.Request().ChangedFiles, Findings: []report.Finding{{Path: line.Path, Line: line.Line, Title: "Defect", Body: "Why", Evidence: line.Text}}}
	result.Stats = engine.Stats{Requests: 1, UsageKnown: true}
	return prepared, result
}

func answer(request report.Request, outcome report.Outcome, findings ...report.Finding) report.Report {
	reason := ""
	if outcome != report.Completed {
		reason = "stopped"
	}
	return report.Report{Identity: request.Identity, Outcome: outcome, Reason: reason, ReviewedFiles: request.ChangedFiles, Findings: findings}
}

func TestVerifyKeepsAFindingAnIndependentRunReproduces(t *testing.T) {
	prepared, result := verifyFixture(t)
	verifier := &stub{reply: func(r report.Request) report.Report {
		return answer(r, report.Completed, report.Finding{Path: "page/page.go", Line: r.Lines[0].Line, Title: "Same bug", Body: "Again", Evidence: r.Lines[0].Text})
	}}
	verified, summary := verify(context.Background(), prepared, verifier, result)
	if summary == nil || summary.Confirmed != 1 || len(verified.Report.Findings) != 1 || verified.Stats.Requests != 2 {
		t.Fatalf("summary = %+v, findings %d, requests %d", summary, len(verified.Report.Findings), verified.Stats.Requests)
	}
	if narrowed := verifier.requests[0]; len(narrowed.ChangedFiles) != 1 || narrowed.ChangedFiles[0] != "page/page.go" || narrowed.ExcludedFiles != nil {
		t.Fatalf("the verifier was not narrowed to the finding's file: %+v", narrowed)
	}
	if err := prepared.Validate(verified.Report); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyDropsAFindingTheIndependentRunDoesNotReproduce(t *testing.T) {
	prepared, result := verifyFixture(t)
	verifier := &stub{reply: func(r report.Request) report.Report { return answer(r, report.Completed) }}
	verified, summary := verify(context.Background(), prepared, verifier, result)
	if summary.Rejected != 1 || len(verified.Report.Findings) != 0 {
		t.Fatalf("summary = %+v, findings %v", summary, verified.Report.Findings)
	}
	if err := prepared.Validate(verified.Report); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyNeverTreatsAVerifierFailureAsRejection(t *testing.T) {
	prepared, result := verifyFixture(t)
	for name, reply := range map[string]func(report.Request) report.Report{
		"failed":  func(r report.Request) report.Report { return answer(r, report.Failed) },
		"partial": func(r report.Request) report.Report { return answer(r, report.Partial) },
		"invalid": func(r report.Request) report.Report {
			report := answer(r, report.Completed)
			report.ReviewedFiles = nil // completed without coverage fails validation
			return report
		},
	} {
		verified, summary := verify(context.Background(), prepared, &stub{reply: reply}, result)
		if summary.Unverified != 1 || len(verified.Report.Findings) != 1 {
			t.Errorf("%s: %+v", name, summary)
		}
	}
}

func TestVerifyLeavesResultsWithoutFindingsOrCompletionUntouched(t *testing.T) {
	prepared, result := verifyFixture(t)
	never := &stub{reply: func(report.Request) report.Report { t.Fatal("verifier ran"); return report.Report{} }}
	failed := result
	failed.Report.Outcome, failed.Report.Findings = report.Failed, nil
	if _, summary := verify(context.Background(), prepared, never, failed); summary != nil {
		t.Fatal("verified a failed review")
	}
	clean := result
	clean.Report.Findings = nil
	if _, summary := verify(context.Background(), prepared, never, clean); summary != nil {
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
	verifier := &stub{reply: func(r report.Request) report.Report {
		return answer(r, report.Completed, report.Finding{Path: "page/page.go", Line: r.Lines[0].Line, Title: "x", Body: "y", Evidence: r.Lines[0].Text})
	}}
	verified, summary := verify(context.Background(), prepared, verifier, result)
	if len(verifier.requests) != maxVerified || summary.Unverified != 4 || len(verified.Report.Findings) != maxVerified+4 {
		t.Fatalf("runs %d, summary %+v", len(verifier.requests), summary)
	}
}
