package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// sequence stands in for a reviewer whose nth run returns the nth report, concluded
// unless unfinished names the run; it keeps every request it was given so a test can
// read what the verifier was told.
type sequence struct {
	reports    []func(report.Request) report.Report
	unfinished map[int]bool
	requests   []report.Request
}

func (s *sequence) Profile() Profile { return Profile{Adapter: "stub"} }
func (s *sequence) Close()           {}
func (s *sequence) Run(ctx context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) Result {
	s.requests = append(s.requests, request)
	n := len(s.requests) - 1
	return Result{Report: s.reports[n](request), Concluded: !s.unfinished[n], Stats: Stats{Requests: 1, ElapsedMillis: 10, UsageKnown: true, PromptTokens: 5}}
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

// confirming is a second pass that reports the given findings and finishes partial.
func confirming(summary string, findings ...report.Finding) func(report.Request) report.Report {
	return func(request report.Request) report.Report {
		if findings == nil {
			findings = []report.Finding{}
		}
		return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Summary: summary, Findings: findings}
	}
}

func TestVerifyKeepsConfirmedFindingsAndSavesTheRestAsUnconfirmed(t *testing.T) {
	prepared := prepare(t)
	// The verifier confirms candidate 1 (the P0, listed first) under a new title and
	// does not report the other again.
	reviewer := &sequence{reports: []func(report.Request) report.Report{first, confirming("The first claim has a guard.", report.Finding{Path: "code.go", Line: 2, Title: "[1] Strong claim, reworded", Body: "Still wrong", Evidence: "second"})}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(reviewer.requests) != 2 {
		t.Fatalf("the verifier ran %d times", len(reviewer.requests)-1)
	}
	asked := reviewer.requests[1]
	if asked.Instructions != "focus\n\nRefute these." || !reflect.DeepEqual(asked.Candidates, []string{"1. code.go:2 [P0] Strong claim — Definitely wrong", "2. code.go:1 Weak claim — Probably wrong"}) {
		t.Fatalf("the verifier must get the instructions and brief, and the numbered candidates by severity as data: %q %q", asked.Instructions, asked.Candidates)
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
}

// The number names the candidate: a finding without one, with one no candidate has,
// or with one at another line confirms nothing, and a number two findings share
// confirms neither. Two candidates on one line are told apart by their numbers.
func TestVerifyMatchesCandidatesByNumberOnly(t *testing.T) {
	prepared := prepare(t)
	at := func(line int, title string) report.Finding {
		evidence := map[int]string{1: "admitted", 2: "second"}[line]
		return report.Finding{Path: "code.go", Line: line, Title: title, Body: "Still wrong", Evidence: evidence}
	}
	for name, test := range map[string]struct {
		second []report.Finding
		kept   string
	}{
		"no number":      {[]report.Finding{at(2, "Strong claim")}, ""},
		"out of range":   {[]report.Finding{at(2, "[3] Strong claim"), at(1, "[0] Weak claim")}, ""},
		"other line":     {[]report.Finding{at(1, "[1] Strong claim")}, ""},
		"shared number":  {[]report.Finding{at(2, "[1] Strong claim"), at(1, "[1] Weak claim")}, ""},
		"both confirmed": {[]report.Finding{at(1, "[2] Weak claim"), at(2, "[1]Strong claim")}, "Weak claim,Strong claim"},
	} {
		reviewer := &sequence{reports: []func(report.Request) report.Report{first, confirming("", test.second...)}}
		result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
		var titles []string
		for _, finding := range result.Report.Findings {
			titles = append(titles, finding.Title)
		}
		if strings.Join(titles, ",") != test.kept || len(result.Report.Findings)+len(result.Verification.Unconfirmed) != 2 || result.Verification.Failed != "" {
			t.Errorf("%s: kept %v, verification %+v", name, titles, result.Verification)
		}
	}
	// Two candidates on one line: confirming the second keeps only the second.
	twice := func(request report.Request) report.Report {
		return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{
			{Path: "code.go", Line: 1, Severity: report.P1, Title: "Alpha", Body: "a", Evidence: "admitted"},
			{Path: "code.go", Line: 1, Severity: report.P1, Title: "Beta", Body: "b", Evidence: "admitted"},
		}}
	}
	reviewer := &sequence{reports: []func(report.Request) report.Report{twice, confirming("", at(1, "[2] Beta, confirmed"))}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(result.Report.Findings) != 1 || result.Report.Findings[0].Title != "Beta" || len(result.Verification.Unconfirmed) != 1 || result.Verification.Unconfirmed[0].Title != "Alpha" {
		t.Fatalf("findings = %+v, verification = %+v", result.Report.Findings, result.Verification)
	}
}

// A verifier that fails, does not reach an accepted finish, or finishes partial
// without reading a candidate's file decides nothing: the first pass's findings stand
// and the result says it was not verified. One that is partial but finished and read
// every candidate's file counts.
func TestVerifyThatDoesNotConcludeKeepsEveryFinding(t *testing.T) {
	prepared := prepare(t)
	for name, test := range map[string]struct {
		second     func(report.Request) report.Report
		unfinished bool
		failed     string
	}{
		"failed": {func(r report.Request) report.Report {
			return report.Report{Identity: r.Identity, Outcome: report.Failed, Reason: "Provider returned HTTP 500"}
		}, true, "Provider returned HTTP 500"},
		// The provider failed after the verifier read the candidates' file: its partial
		// report covers them but it never finished, so it refuted nothing.
		"unfinished": {func(r report.Request) report.Report {
			return report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "the reviewer did not finish", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{}}
		}, true, "the reviewer did not finish"},
		"unfinished without a reason": {func(r report.Request) report.Report {
			return report.Report{Identity: r.Identity, Outcome: report.Failed, Reason: "x", ReviewedFiles: []string{}, Findings: []report.Finding{}}
		}, true, "x"},
		"partial elsewhere": {func(r report.Request) report.Report {
			return report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "ran out of time", ReviewedFiles: []string{}}
		}, false, "the verifier did not review code.go: ran out of time"},
		"invalid": {func(r report.Request) report.Report { return report.Report{Outcome: report.Completed} }, false, "the verifier's report failed validation"},
	} {
		reviewer := &sequence{reports: []func(report.Request) report.Report{first, test.second}, unfinished: map[int]bool{1: test.unfinished}}
		result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
		if len(result.Report.Findings) != 2 || result.Verification == nil || result.Verification.Failed != test.failed || len(result.Verification.Unconfirmed) != 0 {
			t.Errorf("%s: findings %d, verification %+v", name, len(result.Report.Findings), result.Verification)
		}
		if view := NewView(result); view.Verification != "not verified: "+test.failed {
			t.Errorf("%s: view phrase %q", name, view.Verification)
		}
	}
}

// A cancellation during the second pass cancels the whole review, as one during the
// first does: no findings are shown and the outcome is cancelled.
func TestCancelledVerificationCancelsTheReview(t *testing.T) {
	prepared := prepare(t)
	ctx, cancel := context.WithCancel(context.Background())
	reviewer := &sequence{reports: []func(report.Request) report.Report{first, func(r report.Request) report.Report {
		cancel()
		return report.Report{Identity: r.Identity, Outcome: report.Cancelled, Reason: "Review cancelled"}
	}}, unfinished: map[int]bool{1: true}}
	result := prepared.Verify(ctx, reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if result.Report.Outcome != report.Cancelled || len(result.Report.Findings) != 0 || result.Concluded || result.Verification.Failed != "the verification pass was cancelled" || result.Stats.Requests != 2 {
		t.Fatalf("report = %+v, verification = %+v", result.Report, result.Verification)
	}
}

func TestVerifyDoesNotRunWithoutFindings(t *testing.T) {
	prepared := prepare(t)
	reviewer := &sequence{reports: []func(report.Request) report.Report{confirming("")}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	if len(reviewer.requests) != 1 || result.Verification == nil || len(result.Verification.Unconfirmed) != 0 || result.Verification.Failed != "" {
		t.Fatalf("runs %d, verification %+v", len(reviewer.requests), result.Verification)
	}
	// A review that failed has nothing to verify and says so rather than counting zero.
	reviewer = &sequence{reports: []func(report.Request) report.Report{func(r report.Request) report.Report {
		return report.Report{Identity: r.Identity, Outcome: report.Failed, Reason: "Provider request failed"}
	}}, unfinished: map[int]bool{0: true}}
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
	reviewer := &sequence{reports: []func(report.Request) report.Report{many, confirming("")}}
	result := prepared.Verify(context.Background(), reviewer, "Refute these.", prepared.Review(context.Background(), reviewer))
	told := strings.Join(reviewer.requests[1].Candidates, "\n")
	listed := len(reviewer.requests[1].Candidates)
	if len(told) > maxCandidateBytes+100 || listed == 0 || listed == 12 || strings.Contains(told, strings.Repeat("b", 501)) {
		t.Fatalf("listed %d candidates in %d bytes", listed, len(told))
	}
	if len(result.Report.Findings) != 12-listed || len(result.Verification.Unconfirmed) != listed {
		t.Fatalf("kept %d, unconfirmed %d, listed %d", len(result.Report.Findings), len(result.Verification.Unconfirmed), listed)
	}
}
