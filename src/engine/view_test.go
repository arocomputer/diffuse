package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestViewOrdersFindingsAndMeasuresCoverageAgainstTheChange(t *testing.T) {
	var result ReviewResult
	result.Report.ReviewedFiles = []string{"a.go", "b.go"}
	result.Report.Findings = []report.Finding{{Path: "b.go", Line: 9}, {Path: "a.go", Line: 5, Severity: report.P2}, {Path: "b.go", Line: 1}, {Path: "c.go", Line: 2, Severity: report.P0}, {Path: "a.go", Line: 1, Severity: report.P2}}
	result.ChangedFiles = []string{"a.go", "b.go", "c.go", ".env"}
	result.Exclusions = []capture.Exclusion{{Path: ".env", Reason: "environment file"}, {Path: "docs/agents.md", Reason: "agent configuration"}}
	view := NewView(result)
	want := []report.Finding{{Path: "c.go", Line: 2, Severity: report.P0}, {Path: "a.go", Line: 1, Severity: report.P2}, {Path: "a.go", Line: 5, Severity: report.P2}, {Path: "b.go", Line: 1}, {Path: "b.go", Line: 9}}
	if !reflect.DeepEqual(view.Findings, want) {
		t.Fatalf("order = %v", view.Findings)
	}
	if view.Count(report.P0) != 1 || view.Count(report.P1) != 0 || view.Count(report.P2) != 2 || view.Count("") != 2 {
		t.Fatal("counts", view)
	}
	// Only the withheld changed file counts against coverage; a withheld context file does not.
	if view.Reviewed != 2 || view.Changed != 4 || len(view.Withheld) != 1 || view.Withheld[0].Path != ".env" {
		t.Fatalf("coverage = %+v", view)
	}
}

func TestViewOfAnOlderRecordWithoutChangedFilesStillLoads(t *testing.T) {
	var result ReviewResult
	if err := json.Unmarshal([]byte(`{"report":{"reviewed_files":["a.go"]},"exclusions":[{"path":"x","reason":"r"}]}`), &result); err != nil {
		t.Fatal(err)
	}
	view := NewView(result)
	if view.Changed != 0 || view.Reviewed != 1 || len(view.Withheld) != 1 {
		t.Fatalf("view = %+v", view)
	}
}

// A clean tree with an excluded unchanged file is a change with no changed file, not
// an old record: saved and loaded again, it still shows nothing as withheld.
func TestSavedEmptyChangeIsNotMistakenForAnOlderRecord(t *testing.T) {
	result := ReviewResult{ChangedFiles: []string{}, Exclusions: []capture.Exclusion{{Path: ".env", Reason: "sensitive path"}}}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var loaded ReviewResult
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if view := NewView(loaded); len(view.Withheld) != 0 || view.Changed != 0 {
		t.Fatalf("view = %+v", view)
	}
}

func TestReviewRecordsTheCapturedChangedFiles(t *testing.T) {
	directory := preparationFixture(t)
	reviewer := &stubInvestigator{report: func(request report.Request) report.Report {
		return report.Report{Identity: request.Identity, Outcome: report.Partial, Reason: "withheld", ReviewedFiles: []string{"code.go"}}
	}}
	result, err := Review(context.Background(), directory, Preparation{Capture: capture.Options{Base: "HEAD"}}, reviewer)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ChangedFiles) != 2 || len(result.Exclusions) != 1 {
		t.Fatalf("changed %v, exclusions %v", result.ChangedFiles, result.Exclusions)
	}
}
