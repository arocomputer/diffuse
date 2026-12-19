package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

type stubInvestigator struct {
	seen   []string
	report func(report.Request) report.Report
}

func (s *stubInvestigator) Run(ctx context.Context, request report.Request, source *capture.Source) Result {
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
	reviewer := &stubInvestigator{report: func(request report.Request) report.Report {
		return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "Sensitive source excluded", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{{Path: "code.go", Line: 1, Title: "Example defect", Body: "Example triggering conditions", Evidence: "admitted"}}}
	}}
	prepared, err := Prepare(t.Context(), directory, Preparation{Capture: capture.Options{Base: "HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	result := prepared.Review(t.Context(), reviewer)
	if len(result.ChangedFiles) != 2 || len(result.Exclusions) != 1 {
		t.Fatalf("changed %v, exclusions %v", result.ChangedFiles, result.Exclusions)
	}
	if strings.Contains(strings.Join(reviewer.seen, "\n"), "secret") {
		t.Fatal("excluded source reached the reviewer")
	}
	if result.Report.Outcome != report.Partial || len(result.Report.Findings) != 1 || result.Stats.Requests != 1 {
		t.Fatal("shared review did not run correctly", result)
	}
}

func TestVerificationRequiresACompleteRebuttalOnTheFrozenHead(t *testing.T) {
	for _, quote := range []string{"admitted", "unseen", ""} {
		prepared, err := Prepare(t.Context(), preparationFixture(t), Preparation{Capture: capture.Options{Base: "HEAD"}, Verify: true, Disclosure: capture.Policy{Allow: []string{".env"}}})
		if err != nil {
			t.Fatal(err)
		}
		reviewer := &stubInvestigator{report: func(r report.Request) report.Report {
			rep := report.Report{Identity: r.Identity, Outcome: report.Completed, ReviewedFiles: r.ChangedFiles}
			rep.Findings = []report.Finding{{Path: "code.go", Line: 1, Title: "Missing guard", Body: "Empty input fails", Evidence: "admitted"}}
			return rep
		}}
		verifier := &stubInvestigator{report: func(r report.Request) report.Report {
			if !r.Verifying || len(r.Reported) != 1 {
				t.Fatal("expected one finding to verify")
			}
			rep := report.Report{Identity: r.Identity, Outcome: report.Completed, ReviewedFiles: r.ChangedFiles}
			if quote != "" {
				rep.Rechecks = []report.Recheck{{Previous: r.Reported[0], Status: "fixed", Reason: "The guard handles this case", Evidence: quote, Path: "code.go", Line: 1}}
			}
			return rep
		}}
		got := prepared.ReviewWithVerifier(t.Context(), reviewer, verifier)
		if got.Stats.Requests != 2 || got.Verification == nil || got.Verification.Stats == nil || got.Verification.Stats.Requests != 1 || len(verifier.seen) == 0 {
			t.Fatalf("verification did not run: %+v", got)
		}
		if quote == "admitted" {
			if got.Report.Outcome != report.Completed || len(got.Report.Findings) != 0 || len(got.Verification.Unconfirmed) != 1 {
				t.Fatalf("rebuttal missing: %+v", got)
			}
		} else if got.Report.Outcome != report.Partial || len(got.Report.Findings) != 1 {
			t.Fatalf("lost finding on failed verification: %+v", got)
		}
	}
}
