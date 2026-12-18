package tools

import (
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestPagedDiffRequiresEveryChangedLineOnItsOwnSide(t *testing.T) {
	req, _ := toolsChange()
	req.ChangedFiles = []string{"code.go"}
	req.Lines = []report.ChangedLine{
		{Path: "code.go", Line: 2, Text: "guard()", Removed: true},
		{Path: "code.go", Line: 2, Text: "work()"},
		{Path: "code.go", Line: 20, Text: "more()"},
	}
	source := capture.NewSource(capture.Snapshot{Diffs: map[string]string{"code.go": "--- a/code.go\n+++ b/code.go\n@@ -2 +2 @@\n-guard()\n+work()\n@@ -19,0 +20 @@\n+more()\n\\ No newline at end of file\n"}})
	session := NewSession(source, req, nil, nil)
	page := accept(t, session, "diff", `{"path":"code.go","start":1,"count":1}`)
	if !strings.Contains(page, "2\t-\t-guard()") || !strings.Contains(page, "start=2") {
		t.Fatal(page)
	}
	reject(t, session, "report", strings.Replace(finding, "return a - b", "work()", 1), "from head")
	accept(t, session, "report", `{"path":"code.go","line":2,"side":"base","severity":"P1","title":"Guard removed","body":"Empty input now panics","evidence":"guard()","support":null}`)
	partial := session.Report()
	if len(partial.PartialFiles) != 1 || len(partial.ReviewedFiles) != 0 || !partial.Findings[0].Removed || report.Validate(req, partial) != nil {
		t.Fatal(partial)
	}
	accept(t, session, "diff", `{"path":"code.go","start":2,"count":1}`)
	const finish = `{"new_findings":1,"outcome":"completed","title":"Update the example behavior","summary":"The guard changed.","reason":""}`
	reject(t, session, "finish", finish, "code.go:20 (head)")
	last := accept(t, session, "diff", `{"path":"code.go","start":3,"count":1}`)
	if !strings.Contains(last, "No newline at end of file") {
		t.Fatal(last)
	}
	accept(t, session, "finish", finish)
	if got := session.Report(); len(got.PartialFiles) != 0 || report.Validate(req, got) != nil {
		t.Fatal(got)
	}
}

func TestSearchPreviewsCannotStandInForFullLines(t *testing.T) {
	req, _ := toolsChange()
	req.ChangedFiles = []string{"code.go"}
	long := strings.Repeat("a", 1500)
	req.Lines = append(req.Lines, report.ChangedLine{Path: "code.go", Line: 3, Text: long})
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Content: []byte("func add()\n\treturn a - b\n" + long + "\n")}}})
	session := NewSession(source, req, nil, nil)
	accept(t, session, "search", `{"side":"head","query":"return","context":0}`)
	reject(t, session, "report", finding, "read code.go:2")
	accept(t, session, "search", `{"side":"head","query":"return","context":1}`)
	accept(t, session, "report", finding)
	reject(t, session, "finish", `{"new_findings":1,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Subtraction."}`, "code.go:3 (head)")
}
