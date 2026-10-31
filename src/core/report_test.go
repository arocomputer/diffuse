package core

import (
	"strings"
	"testing"
)

// exampleReview supplies trusted diff input and a matching candidate without an agent.
func exampleReview() (ReviewRequest, ReviewReport) {
	request := ReviewRequest{
		Identity:     ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)},
		ChangedFiles: []string{"expiry.go"},
		Lines:        []ChangedLine{{Path: "expiry.go", Line: 8, Text: "return now.After(expiry)"}},
	}
	report := ReviewReport{
		Identity: request.Identity, Outcome: Completed, ReviewedFiles: []string{"expiry.go"},
		Findings: []Finding{{Path: "expiry.go", Line: 8, Title: "Boundary mismatch",
			Body: "If equality is expired, this comparison accepts an expired token.", Evidence: request.Lines[0].Text}},
	}
	return request, report
}

func TestFindingMustMatchPinnedDiff(t *testing.T) {
	for _, change := range []string{"none", "revision", "workspace", "diff", "base", "file", "line", "evidence", "explanation"} {
		t.Run(change, func(t *testing.T) {
			request, report := exampleReview()
			switch change {
			case "revision":
				report.Identity.HeadSHA = strings.Repeat("a", 40)
			case "workspace":
				report.Identity.WorkspaceDigest = strings.Repeat("e", 64)
			case "diff":
				report.Identity.DiffDigest = strings.Repeat("e", 64)
			case "base":
				report.Identity.BaseSHA = strings.Repeat("e", 40)
			case "file":
				report.Findings[0].Path = "other.go"
			case "line":
				report.Findings[0].Line++
			case "evidence":
				report.Findings[0].Evidence = "invented source"
			case "explanation":
				report.Findings[0].Body = " "
			}
			err := ValidateReport(request, report)
			if (err == nil) != (change == "none") {
				t.Fatalf("validation = %v", err)
			}
		})
	}
}

func TestIncompleteCoverageCannotClaimCompletion(t *testing.T) {
	request, report := exampleReview()
	request.ChangedFiles = append(request.ChangedFiles, "other.go")
	request.Lines = append(request.Lines, ChangedLine{Path: "other.go", Line: 1, Text: "package other"})
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted incomplete coverage as completed")
	}
	report.Outcome = Partial
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted partial review without explanation")
	}
	report.Reason = "Work budget exhausted before other.go"
	if err := ValidateReport(request, report); err != nil {
		t.Fatal(err)
	}
}

func TestExcludedChangedFilesCannotBeClaimedReviewed(t *testing.T) {
	request, report := exampleReview()
	request.ExcludedFiles = []string{"expiry.go"}
	request.Lines = nil
	report.Findings = nil
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted coverage of excluded source")
	}
	report.ReviewedFiles = nil
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted completed review with exclusions")
	}
	report.Outcome, report.Reason = Partial, "Source withheld by operator policy"
	if err := ValidateReport(request, report); err != nil {
		t.Fatal(err)
	}
	report.Identity.ContextDigest = strings.Repeat("f", 64)
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted different disclosure context")
	}
}

func TestExactDuplicateFindingsAreRejected(t *testing.T) {
	request, report := exampleReview()
	report.Findings = append(report.Findings, report.Findings[0])
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted duplicate findings")
	}
}

func TestFailedAndCancelledRunsCannotCarryPublishableFindings(t *testing.T) {
	for _, outcome := range []Outcome{Failed, Cancelled} {
		request, report := exampleReview()
		report.Outcome, report.Reason = outcome, "execution stopped"
		if err := ValidateReport(request, report); err == nil {
			t.Fatalf("accepted findings for %s", outcome)
		}
		report.Findings = nil
		if err := ValidateReport(request, report); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnsafeDiffPathsAreRejected(t *testing.T) {
	for _, file := range []string{"../secret", "/etc/passwd", "a/../b", `C:\secret`, "a\x00b", ".", ""} {
		request, report := exampleReview()
		request.Lines[0].Path = file
		if err := ValidateReport(request, report); err == nil {
			t.Fatalf("accepted path %q", file)
		}
	}
}

func TestAmbiguousDiffAndCoverageAreRejected(t *testing.T) {
	request, report := exampleReview()
	request.Lines = append(request.Lines, request.Lines[0])
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted duplicate diff location")
	}
	request, report = exampleReview()
	report.ReviewedFiles = append(report.ReviewedFiles, report.ReviewedFiles[0])
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted duplicate coverage")
	}
}

func TestReviewRequiresFullCanonicalRevision(t *testing.T) {
	for _, sha := range []string{"abc123", strings.Repeat("g", 40), strings.Repeat("A", 40), strings.Repeat("a", 64)} {
		request, report := exampleReview()
		request.Identity.HeadSHA, report.Identity.HeadSHA = sha, sha
		err := ValidateReport(request, report)
		if (err == nil) != (len(sha) == 64) {
			t.Fatalf("revision %q: %v", sha, err)
		}
	}
}

func TestCompletedReviewMayHaveNoFindingsButMustDeclareCoverage(t *testing.T) {
	request, report := exampleReview()
	report.Findings = nil
	if err := ValidateReport(request, report); err != nil {
		t.Fatal(err)
	}
	report.ReviewedFiles = nil
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted a clean report without coverage")
	}
}

func TestUnknownOutcomeIsNotCompletion(t *testing.T) {
	request, report := exampleReview()
	report.Outcome = ""
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("accepted unspecified outcome")
	}
}

func TestDeletionOnlyFilesStillRequireCoverage(t *testing.T) {
	request, report := exampleReview()
	request.ChangedFiles = append(request.ChangedFiles, "deleted.go")
	if err := ValidateReport(request, report); err == nil {
		t.Fatal("ignored deletion-only file")
	}
	report.ReviewedFiles = append(report.ReviewedFiles, "deleted.go")
	if err := ValidateReport(request, report); err != nil {
		t.Fatal(err)
	}
}
