package capture

import (
	"strings"
	"testing"
)

func TestSymbolSearchUsesPhysicalGoLinesAndMergesContext(t *testing.T) {
	data := "//line other.go:900\n// Run()\nconst example = \"Run()\"\nfunc Run() {}\nfunc use() { Run() }\nfunc Runner() {}\n"
	source := NewSource(Snapshot{Files: map[string]File{"run.go": {Content: []byte(data)}}})
	got, err := source.Search(t.Context(), SearchQuery{Side: "head", Query: "Run", Mode: "symbol", Context: 1})
	if err != nil || len(got.Lines) != 4 || got.Lines[0].Line != 3 || got.Lines[0].Match || !got.Lines[1].Match || !got.Lines[2].Match || got.Lines[3].Match {
		t.Fatalf("symbol windows: %+v %v", got, err)
	}
}

// Paging must honor the match limit even when a dense match spans two pages.
func TestSearchResumesAtTheFirstOmittedMatch(t *testing.T) {
	data := strings.Repeat("call(1)\n", 51) + "other()\n"
	source := NewSource(Snapshot{Files: map[string]File{"use.py": {Content: []byte(data)}}})
	q := SearchQuery{Side: "head", Query: `^call\([0-9]+\)`, Mode: "regex", Context: 2}
	page, err := source.Search(t.Context(), q)
	if err != nil || page.Next != 50 || !page.Truncated {
		t.Fatal(page.Next, err)
	}
	q.Offset = page.Next
	page, err = source.Search(t.Context(), q)
	if err != nil || page.Next != 0 || len(page.Lines) != 4 || page.Lines[2].Line != 51 || !page.Lines[2].Match {
		t.Fatal(page, err)
	}
}
