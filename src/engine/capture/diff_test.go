package capture

import (
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestChangedLinesKeepHunkLocationsAndLiteralPlusPrefixes(t *testing.T) {
	patch := "--- a/before\n+++ b/after\n@@ -2 +2,2 @@\n-old\n+++literal\n+second\n@@ -8,0 +10 @@\n+last\n\\ No newline at end of file\n"
	lines, err := changedLines("file.txt", []byte(patch))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 || !lines[0].Removed || lines[0].Line != 2 || lines[1].Line != 2 || lines[1].Text != "++literal" || lines[2].Line != 3 || lines[3].Line != 10 || lines[3].Text != "last" {
		t.Fatal(lines)
	}
}

func TestChangedLinesPreserveCRLFBytes(t *testing.T) {
	lines, err := changedLines("file.txt", []byte("@@ -0,0 +1,2 @@\n+hello\r\n+\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].Text != "hello\r" || lines[1].Text != "\r" {
		t.Fatal("line evidence lost CRLF bytes", lines)
	}
}

func TestChangedLinesCountContextLinesInHunksWithContext(t *testing.T) {
	patch := "@@ -1,3 +1,4 @@\n one\n-two\n+2\n+2b\n three\n@@ -10,2 +11,3 @@\n ten\n+eleven\n\\ No newline at end of file\n"
	lines, err := changedLines("file.txt", []byte(patch))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 || !lines[0].Removed || lines[0].Line != 2 || lines[1].Text != "2" || lines[2].Line != 3 || lines[3].Line != 12 || lines[3].Text != "eleven" {
		t.Fatal(lines)
	}
}

func TestExcerptsRespectSideAndHunkBoundaries(t *testing.T) {
	s := Snapshot{Diffs: map[string]string{"a": "@@ -1,4 +1,4 @@\n-old\n+new\n b\n c\n d\n@@ -30 +30 @@\n-other\n+next\n"}}
	old := report.Finding{Path: "a", Line: 1, Removed: true, Evidence: "old"}
	next := report.Finding{Path: "a", Line: 30, Evidence: "next"}
	windows := s.Excerpts([]report.Finding{old, next})
	if rows := windows.For(old); len(rows) != 4 || rows[0].Head != 0 || rows[3].Text != "c" {
		t.Fatal(rows)
	}
	if rows := windows.For(next); len(rows) != 2 || rows[0].Text != "other" {
		t.Fatal(rows)
	}
	old.Removed = false
	if windows.For(old) != nil {
		t.Fatal("matched the wrong side")
	}
}
