package harness

import (
	"reflect"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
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

// The diff in the first message is bounded: diffs are included whole, in path order,
// while they fit, and the paths that did not fit are named instead.
func TestOversizedDiffIsCutByWholeFilesAndNamed(t *testing.T) {
	big := "--- a/b.go\n+++ b/b.go\n" + strings.Repeat("+x\n", maxDiffBytes/3)
	source := capture.NewSource(capture.Snapshot{Diffs: map[string]string{"a.go": "--- a/a.go\n+++ b/a.go\n+a\n", "b.go": big, "c.go": "--- a/c.go\n+++ b/c.go\n+c\n"}})
	b := newBrief(report.Request{ChangedFiles: []string{"a.go", "b.go", "c.go"}}, source, nil)
	if b.Diff != "--- a/a.go\n+++ b/a.go\n+a\n--- a/c.go\n+++ b/c.go\n+c\n" || !reflect.DeepEqual(b.DiffTruncated, []string{"b.go"}) {
		t.Fatalf("diff = %q, truncated = %v", b.Diff, b.DiffTruncated)
	}
}
