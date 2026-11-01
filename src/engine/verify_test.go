package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// sequence stands in for a reviewer whose nth run returns the nth report; it keeps
// every request it was given so a test can read what the verifier was told.
type sequence struct {
	reports  []func(report.Request) report.Report
	requests []report.Request
}

func (s *sequence) Profile() Profile { return Profile{Adapter: "stub"} }
func (s *sequence) Close()           {}
func (s *sequence) Run(ctx context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) Result {
	s.requests = append(s.requests, request)
	return Result{Report: s.reports[len(s.requests)-1](request), Stats: Stats{Requests: 1, ElapsedMillis: 10, UsageKnown: true, PromptTokens: 5}}
}

// prepare captures the fixture with two added lines, so findings can sit on different lines.
func prepare(t *testing.T) *Prepared {
	t.Helper()
	directory := preparationFixture(t)
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("admitted\nsecond\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prepared, err := Prepare(context.Background(), directory, Preparation{Capture: capture.Options{Base: "HEAD"}, Instructions: "focus"})
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

// first is the first pass: two findings, one per added line, the second one rated.
func first(request report.Request) report.Report {
	return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{
		{Path: "code.go", Line: 1, Title: "Weak claim", Body: "Probably wrong", Evidence: "admitted"},
		{Path: "code.go", Line: 2, Severity: report.P0, Title: "Strong claim", Body: "Definitely wrong", Evidence: "second"},
	}}
}

func TestVerifyKeepsConfirmedFindingsAndSavesTheRestAsUnconfirmed(t *testing.T) {
	prepared := prepare(t)
	// The verifier confirms the second candidate under a new title and does not report
	// the first again.
	reviewer := &sequence{reports: []func(report.Request) report.Report{first, func(request report.Request) report.Report {
		return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Summary: "The first claim has a guard.", Findings: []report.Finding{{Path: "code.go", Line: 2, Title: "Strong claim, reworded", Body: "Still wrong", Evidence: "second"}}}
	}}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(reviewer.requests) != 2 {
		t.Fatalf("the verifier ran %d times", len(reviewer.requests)-1)
	}
	if told := reviewer.requests[1].Instructions; told != "focus\n\nRefute these.\n\nFindings of the previous pass:\n- code.go:2 [P0] Strong claim\n  Definitely wrong\n- code.go:1 Weak claim\n  Probably wrong" {
		t.Fatalf("the verifier must get the instructions, the brief and the candidates by severity:\n%s", told)
	}
	if len(result.Report.Findings) != 1 || result.Report.Findings[0].Title != "Strong claim" || len(result.Verification.Unconfirmed) != 1 || result.Verification.Unconfirmed[0].Title != "Weak claim" || result.Verification.Summary != "The first claim has a guard." || result.Verification.Failed != "" {
		t.Fatalf("result = %+v, verification = %+v", result.Report.Findings, result.Verification)
	}
	if view := NewView(result); view.Verification != "1 finding, 1 unconfirmed" {
		t.Fatalf("view phrase = %q", view.Verification)
	}
	if result.Stats.Requests != 2 || result.Stats.ElapsedMillis != 20 || result.Stats.PromptTokens != 10 || !result.Stats.UsageKnown {
		t.Fatalf("both passes count: %+v", result.Stats)
	}
	// A finding the verifier adds that matches no candidate is ignored, and a candidate
	// confirmed at another line is not confirmed.
	reviewer = &sequence{reports: []func(report.Request) report.Report{first, func(request report.Request) report.Report {
		return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{{Path: "code.go", Line: 1, Title: "Strong claim", Body: "Moved", Evidence: "admitted"}}}
	}}}
	result = prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(result.Report.Findings) != 1 || result.Report.Findings[0].Title != "Weak claim" || len(result.Verification.Unconfirmed) != 1 || result.Verification.Unconfirmed[0].Title != "Strong claim" {
		t.Fatalf("findings = %+v, verification = %+v", result.Report.Findings, result.Verification)
	}
}

// A verifier that fails, is cancelled, or finishes partial without reading a
// candidate's file decides nothing: the first pass's findings stand and the result
// says it was not verified. One that is partial but read every candidate's file counts.
func TestVerifyThatDoesNotConcludeKeepsEveryFinding(t *testing.T) {
	prepared := prepare(t)
	for name, test := range map[string]struct {
		second func(report.Request) report.Report
		failed string
	}{
		"failed": {func(r report.Request) report.Report {
			return report.Report{Identity: r.Identity, Outcome: report.Failed, Reason: "Provider returned HTTP 500"}
		}, "Provider returned HTTP 500"},
		"partial elsewhere": {func(r report.Request) report.Report {
			return report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "ran out of time", ReviewedFiles: []string{}}
		}, "the verifier did not review code.go: ran out of time"},
		"invalid": {func(r report.Request) report.Report { return report.Report{Outcome: report.Completed} }, "the verifier's report failed validation"},
	} {
		reviewer := &sequence{reports: []func(report.Request) report.Report{first, test.second}}
		result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
		if len(result.Report.Findings) != 2 || result.Verification == nil || result.Verification.Failed != test.failed || len(result.Verification.Unconfirmed) != 0 {
			t.Errorf("%s: findings %d, verification %+v", name, len(result.Report.Findings), result.Verification)
		}
		if view := NewView(result); view.Verification != "not verified: "+test.failed {
			t.Errorf("%s: view phrase %q", name, view.Verification)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	reviewer := &sequence{reports: []func(report.Request) report.Report{first, func(r report.Request) report.Report {
		cancel()
		return report.Report{Identity: r.Identity, Outcome: report.Cancelled, Reason: "Review cancelled"}
	}}}
	result := prepared.Verify(ctx, reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(result.Report.Findings) != 2 || result.Verification.Failed != "the verification pass was cancelled" {
		t.Fatalf("cancelled: %+v", result.Verification)
	}
}

func TestVerifyDoesNotRunWithoutFindings(t *testing.T) {
	prepared := prepare(t)
	reviewer := &sequence{reports: []func(report.Request) report.Report{func(r report.Request) report.Report {
		return report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{}}
	}}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(reviewer.requests) != 1 || result.Verification == nil || len(result.Verification.Unconfirmed) != 0 || result.Verification.Failed != "" {
		t.Fatalf("runs %d, verification %+v", len(reviewer.requests), result.Verification)
	}
	// A review that failed has nothing to verify and says so rather than counting zero.
	reviewer = &sequence{reports: []func(report.Request) report.Report{func(r report.Request) report.Report {
		return report.Report{Identity: r.Identity, Outcome: report.Failed, Reason: "Provider request failed"}
	}}}
	result = prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(reviewer.requests) != 1 || result.Verification.Failed != "the review did not complete" {
		t.Fatalf("runs %d, verification %+v", len(reviewer.requests), result.Verification)
	}
}

// Candidates beyond the 4 KiB list are not given to the verifier and so cannot be
// refuted; they are kept as reported rather than dropped unseen.
func TestVerifyKeepsCandidatesThatDidNotFitTheList(t *testing.T) {
	prepared := prepare(t)
	many := func(r report.Request) report.Report {
		rep := report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}}
		for i := 0; i < 12; i++ {
			rep.Findings = append(rep.Findings, report.Finding{Path: "code.go", Line: 1, Title: strings.Repeat(string(rune('a'+i)), 100), Body: strings.Repeat("b", 600), Evidence: "admitted"})
		}
		return rep
	}
	reviewer := &sequence{reports: []func(report.Request) report.Report{many, func(r report.Request) report.Report {
		return report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{}}
	}}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	told := reviewer.requests[1].Instructions
	listed := strings.Count(told, "\n- code.go:1")
	if len(told) > maxCandidateBytes+100 || listed == 0 || listed == 12 || strings.Contains(told, strings.Repeat("b", 501)) {
		t.Fatalf("listed %d candidates in %d bytes", listed, len(told))
	}
	if len(result.Report.Findings) != 12-listed || len(result.Verification.Unconfirmed) != listed {
		t.Fatalf("kept %d, unconfirmed %d, listed %d", len(result.Report.Findings), len(result.Verification.Unconfirmed), listed)
	}
}
