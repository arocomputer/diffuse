package harness

import (
	"reflect"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/harness/tools"
)

func TestCommentableLinesBecomeRangesPerPath(t *testing.T) {
	lines := []report.ChangedLine{{Path: "a.go", Line: 10}, {Path: "a.go", Line: 11}, {Path: "a.go", Line: 12}, {Path: "a.go", Line: 30}, {Path: "b.go", Line: 1}, {Path: "a.go", Line: 31}}
	want := []commentable{{Path: "a.go", Added: []string{"10-12", "30"}}, {Path: "b.go", Added: []string{"1"}}, {Path: "a.go", Added: []string{"31"}}}
	if got := ranges(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("ranges = %+v", got)
	}
	if got := ranges(nil); len(got) != 0 || got == nil {
		t.Fatalf("no lines must give an empty list, not null: %+v", got)
	}
}

func TestInitialDiffOnlyCreditsCompleteRowsOnTheirOwnSide(t *testing.T) {
	long := strings.Repeat("x", maxDiffBytes)
	source := capture.NewSource(capture.Snapshot{Diffs: map[string]string{
		"a.go":   "@@ -1 +1 @@\n-before\n+" + long + "\n",
		"hidden": "@@ -0,0 +1 @@\n+withheld\n",
	}})
	req := report.Request{ChangedFiles: []string{"hidden", "a.go"}, ExcludedFiles: []string{"hidden"},
		Lines: []report.ChangedLine{{Path: "a.go", Line: 1, Removed: true, Text: "before"}, {Path: "a.go", Line: 1, Text: long}}}
	s := tools.NewSession(source, req, nil)
	diff := s.InitialDiff(t.Context(), maxDiffBytes).Text
	if !strings.HasSuffix(diff, "1\t-\t-before") || strings.Contains(diff, "withheld") || len(s.Coverage().Partial) != 1 {
		t.Fatal("initial inspection credited a truncated or withheld row")
	}
	next := s.Call(t.Context(), "diff", []byte(`{"path":"","start":1,"count":200}`))
	if next.IsError || strings.Contains(next.Text, "before") || !strings.Contains(next.Text, long) || len(s.Coverage().Reviewed) != 1 {
		t.Fatal("unread diff did not resume on head")
	}
}

func TestLargeInitialDiffResumesAfterTheLastCompleteRow(t *testing.T) {
	req := report.Request{ChangedFiles: []string{"hidden", "a"}, ExcludedFiles: []string{"hidden"}, Lines: []report.ChangedLine{
		{Path: "hidden", Line: 1, Text: "private"}, {Path: "a", Line: 1, Removed: true, Text: "before"},
	}}
	for n := 1; n <= 200; n++ {
		req.Lines = append(req.Lines, report.ChangedLine{Path: "a", Line: n, Text: "after"})
	}
	s := tools.NewSession(capture.NewSource(capture.Snapshot{}), req, nil)
	first := s.InitialDiff(t.Context(), 90)
	if strings.Contains(first.Text, "private") || !strings.HasSuffix(first.Text, "-1\tbefore\n+1\tafter") || s.Coverage().Unique != 2 || s.Coverage().Ready() {
		t.Fatalf("first page %q", first.Text)
	}
	rest := s.Call(t.Context(), "diff", []byte(`{"path":"","start":1,"count":200}`))
	if rest.IsError || !strings.Contains(rest.Text, "-\t2\t+after") || !s.Coverage().Ready() || s.Coverage().Repeated != 0 {
		t.Fatal("unread changes skipped or duplicated")
	}
}
