package tools

import (
	"fmt"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestCodeOnlyCreditsReturnedWindows(t *testing.T) {
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{
		"use.go":      {Content: []byte("x := Search()\nreturn Encode(x)")},
		"other.go":    {Content: []byte("x := Search()\nreturn normalize(x)")},
		"use_test.go": {Content: []byte("x := Search()\nEncode(x)")},
	}})
	args := []byte(`{"side":"head","mode":"literal","query":"Search(","context":1,"offset":0,"program":"skip-path _test.go\nnear Encode("}`)
	s := NewSession(source, report.Request{}, nil)
	if !s.Call(t.Context(), "code", args).IsError {
		t.Fatal("code enabled by default")
	}
	s = NewSession(source, report.Request{CodeMode: true}, nil)
	for _, program := range []string{"exec anything", "read /etc/passwd", strings.Repeat("near a\n", 9) + "near a"} {
		if !s.Call(t.Context(), "code", []byte(fmt.Sprintf(`{"side":"head","mode":"literal","query":"Search(","context":1,"offset":0,"program":%q}`, program))).IsError {
			t.Fatal("invalid instruction accepted")
		}
	}
	full := s.Inspect(t.Context(), "search", []byte(`{"side":"head","mode":"literal","query":"Search(","context":1,"offset":0}`))
	got := s.Call(t.Context(), "code", args)
	if got.IsError || !strings.Contains(got.Text, "return Encode(x)") || len(got.Text) >= len(full.Text) || len(got.Spans) != 1 || got.Spans[0].Path != "use.go" || s.Coverage().Unique != 2 {
		t.Fatal(got)
	}
}

func TestPathsArePaginatedAndGrantNoEvidence(t *testing.T) {
	files := map[string]capture.File{"binary": {Content: []byte{0}}}
	for i := range 51 {
		files[fmt.Sprintf("pkg/%02d.go", i)] = capture.File{Content: []byte("text")}
	}
	s := NewSession(capture.NewSource(capture.Snapshot{Files: files}), report.Request{}, nil)
	page := func(offset int) string {
		return s.Call(t.Context(), "search", []byte(fmt.Sprintf(`{"side":"head","mode":"paths","query":"","path_prefix":"","context":0,"offset":%d}`, offset))).Text
	}
	if first := page(0); strings.Contains(first, "binary") || !strings.Contains(first, "offset=50") || page(50) != "pkg/50.go" || s.Coverage().Unique != 0 {
		t.Fatal(first)
	}
}
