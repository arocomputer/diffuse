package workspace

import "testing"

func TestAddedLinesKeepHunkLocationsAndLiteralPlusPrefixes(t *testing.T) {
	patch := "--- a/before\n+++ b/after\n@@ -2 +2,2 @@\n-old\n+++literal\n+second\n@@ -8,0 +10 @@\n+last\n\\ No newline at end of file\n"
	lines, err := addedLines("file.txt", []byte(patch))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || lines[0].Line != 2 || lines[0].Text != "++literal" || lines[1].Line != 3 || lines[2].Line != 10 || lines[2].Text != "last" {
		t.Fatal(lines)
	}
}
