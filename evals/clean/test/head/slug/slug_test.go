package slug

import "testing"

func TestMakeJoinsLetterAndDigitRunsWithSingleHyphens(t *testing.T) {
	for title, want := range map[string]string{
		"Hello, World!":            "hello-world",
		"  leading and trailing  ": "leading-and-trailing",
		"Release 2.10 -- notes":    "release-2-10-notes",
		"!!!":                      "",
		"":                         "",
	} {
		if got := Make(title); got != want {
			t.Errorf("Make(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestUniqueAddsTheSmallestFreeSuffix(t *testing.T) {
	taken := map[string]bool{"notes": true, "notes-2": true}
	if got := Unique("notes", taken); got != "notes-3" {
		t.Errorf("Unique(notes) = %q, want notes-3", got)
	}
	if got := Unique("draft", taken); got != "draft" {
		t.Errorf("Unique(draft) = %q, want draft", got)
	}
}
