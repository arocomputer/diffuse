package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func readEvents(r io.Reader) ([]Event, error) {
	decoder := json.NewDecoder(r)
	var events []Event
	for decoder.More() {
		var event Event
		if err := decoder.Decode(&event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// toolsRequest describes an addition to code.go and the deletion of gone.go.
func toolsRequest() report.Request {
	return report.Request{
		Identity:     report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)},
		ChangedFiles: []string{"code.go", "gone.go"},
		Lines:        []report.ChangedLine{{Path: "code.go", Line: 2, Text: "\treturn a - b"}},
	}
}

func toolsChange() (report.Request, *capture.Source) {
	source := capture.NewSource(capture.Snapshot{
		Files:     map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a - b\n}\n")}},
		BaseFiles: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n}\n")}, "gone.go": {Mode: "100644", Content: []byte("package old\n")}},
		Diffs:     map[string]string{"code.go": "--- a/code.go\n+++ b/code.go\n@@ -1,2 +1,3 @@\n func add(a, b int) int {\n+\treturn a - b\n }\n", "gone.go": "--- a/gone.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-package old\n"},
	})
	return toolsRequest(), source
}

func toolsCall(t *testing.T, s *Session, name, arguments string) Result {
	t.Helper()
	return s.Call(context.Background(), name, []byte(arguments))
}

func accept(t *testing.T, s *Session, name, arguments string) string {
	t.Helper()
	result := toolsCall(t, s, name, arguments)
	if result.IsError {
		t.Fatalf("%s %s refused: %s", name, arguments, result.Text)
	}
	return result.Text
}

func reject(t *testing.T, s *Session, name, arguments, want string) {
	t.Helper()
	result := toolsCall(t, s, name, arguments)
	if !result.IsError || !strings.Contains(result.Text, want) {
		t.Fatalf("%s %s: error=%v text=%q, want %q", name, arguments, result.IsError, result.Text, want)
	}
}

const finding = `{"side":"head","path":"code.go","line":2,"title":"add subtracts","body":"add(2, 3) returns -1; every caller gets wrong sums.","severity":"P0","evidence":"return a - b"}`

func TestReadReportFinishYieldsAValidatedReportWithMeasuredCoverage(t *testing.T) {
	request, source := toolsChange()
	var events bytes.Buffer
	s := NewSession(source, request, &events)
	if text := accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`); !strings.HasPrefix(text, "1\tfunc add") || !strings.Contains(text, "2\t\treturn a - b\n") || strings.Contains(text, "truncated") {
		t.Fatalf("read = %q", text)
	}
	if text := accept(t, s, "search", `{"side":"base","query":"func add","path_prefix":""}`); text != "code.go:1\tfunc add(a, b int) int {" {
		t.Fatalf("search = %q", text)
	}
	if text := accept(t, s, "report", finding); text != "recorded finding 1" {
		t.Fatalf("report = %q", text)
	}
	reject(t, s, "finish", `{"new_findings":1,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`, "still unread: gone.go")
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	reject(t, s, "finish", `{"new_findings":1,"outcome":"completed","reason":"","title":"Edit arithmetic\nReview failed","summary":"Changes add."}`, "single line")
	if text := accept(t, s, "finish", `{"new_findings":1,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add and drops gone.go."}`); text != "finished: completed" || !s.Finished() {
		t.Fatalf("finish = %q", text)
	}
	rep := s.Report()
	if err := report.Validate(request, rep); err != nil {
		t.Fatal(err)
	}
	if rep.Outcome != report.Completed || rep.Summary != "Changes add and drops gone.go." || strings.Join(rep.ReviewedFiles, ",") != "code.go,gone.go" || len(rep.Findings) != 1 || rep.Findings[0].Evidence != "\treturn a - b" || rep.Findings[0].Severity != report.P0 {
		t.Fatalf("report = %+v", rep)
	}
	recorded, err := readEvents(&events)
	if err != nil || len(recorded) != 4 || recorded[0].Type != "read" || recorded[0].End != 3 || recorded[1].Type != "finding" || recorded[1].Finding.Title != "add subtracts" || recorded[3].Type != "finish" || recorded[3].Outcome != report.Completed {
		t.Fatalf("events = %+v %v", recorded, err)
	}
}

func TestWrongQuoteIsRefusedWithTheTrueLineAndTheRetryStoresIt(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(finding, "return a - b", "return a + b", 1), `head code.go:2. Retry with this evidence value: "return a - b"`)
	reject(t, s, "finish", `{"new_findings":1,"outcome":"partial","reason":"stopping","title":"Update the example behavior","summary":"Changes add."}`, "report on code.go:2 was refused and not retried")
	accept(t, s, "report", strings.Replace(finding, `"return a - b"`, `"  return a - b  "`, 1))
	if findings := s.Report().Findings; len(findings) != 1 || findings[0].Evidence != "\treturn a - b" {
		t.Fatalf("findings = %+v", findings)
	}
	accept(t, s, "finish", `{"new_findings":1,"outcome":"partial","reason":"gone.go not assessed","title":"Update the example behavior","summary":"Changes add."}`)
	if rep := s.Report(); rep.Outcome != report.Partial || rep.Reason != "gone.go not assessed" || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v", rep)
	}
}

func TestNonCommentableLineIsRefusedWithTheCommentableOnes(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(finding, `"line":2`, `"line":1`, 1), "line 1 of code.go is not commentable; its commentable lines are 2 on head")
	reject(t, s, "report", strings.Replace(finding, `"code.go"`, `"other.go"`, 1), "other.go is not a changed file; the changed files are code.go, gone.go")
	reject(t, s, "report", strings.Replace(finding, `"P0"`, `"high"`, 1), "severity must be P0, P1 or P2")
	reject(t, s, "report", strings.Replace(finding, `"add subtracts"`, `"`+strings.Repeat("x", 121)+`"`, 1), "title must be 1 to 120 characters")
	if len(s.Report().Findings) != 0 {
		t.Fatal("a refused report was recorded")
	}
}

func TestDuplicateFindingIsRefusedByFingerprint(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "report", finding)
	reject(t, s, "report", strings.Replace(finding, "add subtracts", "Add   Subtracts", 1), "already recorded as finding 1")
	if len(s.Report().Findings) != 1 {
		t.Fatal("duplicate recorded")
	}
}

func TestReportNeedsTheAnchorReadFromHead(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"base","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":1}`)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":3,"count":1}`)
	reject(t, s, "report", finding, "read code.go:2 from head")
	accept(t, s, "read", `{"side":"head","path":"code.go","start":2,"count":1}`)
	accept(t, s, "report", finding)
}

func TestCallerCitationNeedsTheReturnedHeadLine(t *testing.T) {
	request := toolsRequest()
	files := map[string]capture.File{
		"code.go":   {Content: []byte("func add(a, b int) int {\n\treturn a - b\n}\n")},
		"caller.go": {Content: []byte("package p //" + strings.Repeat("x", (64<<10)-18) + "\nvar total = add(2, 3)\n  \t\n")},
	}
	s := NewSession(capture.NewSource(capture.Snapshot{Files: files, BaseFiles: files}), request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":2,"count":1}`)
	accept(t, s, "read", `{"side":"base","path":"caller.go","start":2,"count":1}`)
	accept(t, s, "read", `{"side":"head","path":"caller.go","start":1,"count":2}`)
	cited := strings.TrimSuffix(finding, "}") + `,"support":{"path":"caller.go","line":2}}`
	reject(t, s, "report", strings.Replace(cited, "caller.go", "code.go", 1), "support: null")
	reject(t, s, "report", cited, "Inspect caller.go:2 on head")
	accept(t, s, "read", `{"side":"head","path":"caller.go","start":2,"count":1}`)
	accept(t, s, "read", `{"side":"head","path":"caller.go","start":3,"count":1}`)
	reject(t, s, "report", strings.Replace(cited, `"caller.go","line":2`, `"caller.go","line":3`, 1), "nonblank")
	accept(t, s, "report", cited)
	if body := s.Report().Findings[0].Body; !strings.HasSuffix(body, "See caller.go:2.") {
		t.Fatalf("missing citation in %q", body)
	}
}

func TestCompletedBecomesPartialWhenAFileWasWithheld(t *testing.T) {
	request, source := toolsChange()
	request.ChangedFiles = append(request.ChangedFiles, ".env")
	request.ExcludedFiles = []string{".env"}
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":200}`)
	if text := accept(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`); text != "finished: partial (.env was excluded and was not reviewed.)" {
		t.Fatalf("finish = %q", text)
	}
	rep := s.Report()
	if rep.Outcome != report.Partial || rep.Reason != ".env was excluded and was not reviewed." || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v", rep)
	}
	reject(t, s, "report", strings.Replace(finding, `"code.go"`, `".env"`, 1), ".env was withheld from this review")
}

func TestWithheldAgentFilesLeaveAReviewCompleted(t *testing.T) {
	end := `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`
	request, source := toolsChange()
	request.ChangedFiles = append(request.ChangedFiles, "CLAUDE.md")
	request.ExcludedFiles, request.AgentFiles = []string{"CLAUDE.md"}, []string{"CLAUDE.md"}
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":200}`)
	accept(t, s, "finish", end)
	if rep := s.Report(); rep.Outcome != report.Completed || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v, %v", rep, report.Validate(request, rep))
	}
	request.ChangedFiles, request.Lines = []string{"CLAUDE.md"}, nil
	s = NewSession(source, request, nil)
	accept(t, s, "finish", end)
	if rep := s.Report(); rep.Outcome != report.Partial || report.Validate(request, rep) != nil {
		t.Fatalf("nothing was reviewed: %+v", rep)
	}
}

func TestFinishRefusalsNameEverythingAndASecondFinishAbandonsTheRejectedReport(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(finding, `"line":2`, `"line":9`, 1), "not commentable")
	result := toolsCall(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`)
	if !result.IsError || !strings.Contains(result.Text, "report on code.go:9 was refused") || !strings.Contains(result.Text, "still unread: gone.go") {
		t.Fatalf("finish = %+v", result)
	}
	for _, arguments := range []string{`{"new_findings":0,"outcome":"done","reason":"","title":"Update the example behavior","summary":"s"}`, `{"new_findings":0,"outcome":"partial","reason":"","title":"Update the example behavior","summary":"s"}`, `{"new_findings":0,"outcome":"partial","reason":"r","title":"Update the example behavior","summary":""}`, `{"new_findings":0,"outcome":"partial","reason":"r","title":"Update the example behavior","summary":"` + strings.Repeat("s", 1001) + `"}`} {
		if result := toolsCall(t, s, "finish", arguments); !result.IsError || s.Finished() {
			t.Fatalf("finish %s accepted", arguments)
		}
	}
	accept(t, s, "finish", `{"new_findings":0,"outcome":"partial","reason":"gone.go skipped","title":"Update the example behavior","summary":"Changes add."}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	accept(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`)
	if rep := s.Report(); rep.Outcome != report.Completed || report.Validate(request, rep) != nil {
		t.Fatalf("last finish did not win: %+v", rep)
	}
}

func TestAnUnfinishedSessionIsPartialAndKeepsAcceptedFindingsInTheEvents(t *testing.T) {
	request, source := toolsChange()
	var events bytes.Buffer
	s := NewSession(source, request, &events)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "report", finding)
	rep := s.Report()
	if rep.Outcome != report.Partial || rep.Reason != "the reviewer did not finish" || len(rep.Findings) != 1 || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v", rep)
	}
	recorded, err := readEvents(&events)
	if err != nil || len(recorded) != 2 || recorded[1].Finding == nil || recorded[1].Finding.Evidence != "\treturn a - b" {
		t.Fatalf("events = %+v %v", recorded, err)
	}

}

func TestArgumentsAreBounded(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	for _, arguments := range []string{`{"side":"head","path":"code.go","path":"other","start":1,"count":1}`, `{"side":"head","path":"code.go","start":1,"count":1,"shell":"x"}`, `{"side":"head","path":"code.go","start":1,"count":1} {}`, `{"side":"head","path":"../code.go","start":1,"count":1}`, `{"side":"head","path":"code.go","start":1,"count":201}`, `{"side":"head","ſide":"base","path":"code.go","start":1,"count":1}`} {
		if result := toolsCall(t, s, "read", arguments); !result.IsError {
			t.Fatalf("accepted %s", arguments)
		}
	}
	if result := toolsCall(t, s, "shell", `{}`); !result.IsError || !strings.Contains(result.Text, "unknown tool") {
		t.Fatal("a host tool was available")
	}
	if result := toolsCall(t, s, "read", `{"side":"head","path":"`+strings.Repeat("x", maxArgumentBytes)+`","start":1,"count":1}`); !result.IsError || !strings.Contains(result.Text, "exceed") {
		t.Fatal("oversized arguments accepted")
	}
}

func TestReadAndSearchKeepTheirBoundsAndSayHowToContinue(t *testing.T) {
	request := toolsRequest()
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte(strings.Repeat("x\n", 300))}}})
	s := NewSession(source, request, nil)
	if text := accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`); !strings.HasSuffix(text, "200\tx\n[truncated: continue at start=201]") {
		t.Fatalf("read = %q", text[len(text)-60:])
	}
	if text := accept(t, s, "read", `{"side":"head","path":"code.go","start":301,"count":1}`); text != "[end of file]" {
		t.Fatalf("read past end = %q", text)
	}
	if text := accept(t, s, "search", `{"side":"head","query":"x","path_prefix":""}`); strings.Count(text, "\n") != 50 || !strings.HasSuffix(text, "[truncated: continue at offset=50]") {
		t.Fatalf("search = %q", text)
	}
	if text := accept(t, s, "search", `{"side":"head","query":"nothing","path_prefix":""}`); text != "[no matches in admitted files]" {
		t.Fatalf("search = %q", text)
	}

}

func TestOversizedReportIsAnUnresolvedRefusalLikeAnyOther(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	reject(t, s, "report", strings.Replace(finding, "add subtracts", strings.Repeat("x", maxArgumentBytes), 1), "exceed")
	reject(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`, "report with oversized arguments was refused and not retried")
	accept(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`)
}

func TestRefusedReportAfterFinishWithdrawsTheFinish(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	accept(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`)
	reject(t, s, "report", strings.Replace(finding, "return a - b", "return a + b", 1), "evidence does not match")
	if s.Finished() || s.Report().Outcome != report.Partial {
		t.Fatal("finish stood over a refused report")
	}
	accept(t, s, "report", finding)
	accept(t, s, "finish", `{"new_findings":1,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Changes add."}`)
	if rep := s.Report(); !s.Finished() || rep.Outcome != report.Completed || len(rep.Findings) != 1 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestBlankAddedLineIsRefusedAsAnAnchor(t *testing.T) {
	request := toolsRequest()
	request.Lines = append(request.Lines, report.ChangedLine{Path: "code.go", Line: 3, Text: "   "})
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a - b\n   \n}\n")}}})
	s := NewSession(source, request, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(strings.Replace(finding, `"line":2`, `"line":3`, 1), `"return a - b"`, `""`, 1), "line 3 is blank; anchor on the nearest non-blank changed line")
	accept(t, s, "report", finding)
	if rep := s.Report(); len(rep.Findings) != 1 || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v", rep)
	}
}

func TestEndOfFileAfterAnUnreturnableLineIsNotCoverage(t *testing.T) {
	request := toolsRequest()
	request.Lines = []report.ChangedLine{{Path: "code.go", Line: 1, Text: "x"}}
	request.ChangedFiles = []string{"code.go", "long.go"}
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("x\n")}, "long.go": {Mode: "100644", Content: []byte(strings.Repeat("x", 65<<10) + "\n")}}})
	var events bytes.Buffer
	s := NewSession(source, request, &events)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "read", `{"side":"head","path":"long.go","start":1,"count":200}`, "continue at start=2")
	if text := accept(t, s, "read", `{"side":"head","path":"long.go","start":2,"count":200}`); text != "[end of file]" {
		t.Fatalf("read = %q", text)
	}
	reject(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Adds long.go."}`, "still unread: long.go")
	accept(t, s, "finish", `{"new_findings":0,"outcome":"partial","reason":"long.go has a line too long to read.","title":"Update the example behavior","summary":"Adds long.go."}`)
	if rep := s.Report(); strings.Join(rep.ReviewedFiles, ",") != "code.go" || rep.Outcome != report.Partial || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v", rep)
	}
	if recorded, err := readEvents(&events); err != nil || len(recorded) != 2 || recorded[0].Path != "code.go" || recorded[1].Type != "finish" {
		t.Fatalf("events = %+v %v", recorded, err)
	}
}

func TestEmptyChangedFileCountsAsReadAtEndOfFile(t *testing.T) {
	request := toolsRequest()
	request.Lines = []report.ChangedLine{{Path: "code.go", Line: 1, Text: "x"}}
	request.ChangedFiles = []string{"code.go", "empty.go"}
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("x\n")}, "empty.go": {Mode: "100644"}}})
	var events bytes.Buffer
	s := NewSession(source, request, &events)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Adds empty.go."}`, "still unread: empty.go")
	if text := accept(t, s, "read", `{"side":"head","path":"empty.go","start":1,"count":1}`); text != "[end of file]" {
		t.Fatalf("read = %q", text)
	}
	accept(t, s, "finish", `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"Adds empty.go."}`)
	if rep := s.Report(); strings.Join(rep.ReviewedFiles, ",") != "code.go,empty.go" || report.Validate(request, rep) != nil {
		t.Fatalf("report = %+v", rep)
	}
	if recorded, err := readEvents(&events); err != nil || len(recorded) != 3 || recorded[1].Path != "empty.go" || recorded[1].End != 0 {
		t.Fatalf("events = %+v %v", recorded, err)
	}
}

func TestFinishReconcilesNewFindingCountWithAcceptedReports(t *testing.T) {
	req, source := toolsChange()
	req.ChangedFiles = []string{"code.go"}
	s := NewSession(source, req, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":3}`)
	const finish = `{"outcome":"completed","new_findings":1,"reason":"","title":"Edit arithmetic","summary":"Changes add."}`
	reject(t, s, "finish", strings.Replace(finish, `"new_findings":1,`, "", 1), "accepted 0")
	reject(t, s, "finish", finish, "accepted 0")
	if s.Finished() || len(s.Report().Findings) != 0 {
		t.Fatal("a finish cannot manufacture a finding")
	}
	accept(t, s, "report", finding)
	reject(t, s, "finish", strings.Replace(finish, `"new_findings":1`, `"new_findings":0`, 1), "accepted 1")
	accept(t, s, "finish", finish)
}

func TestSearchOffersCorrectionsForMalformedSymbolAndReference(t *testing.T) {
	req, source := toolsChange()
	s := NewSession(source, req, nil)
	reject(t, s, "search", `{"side":"head","query":"add","mode":"references"}`, "file.go#Function")
	reject(t, s, "search", `{"side":"head","query":"add()","mode":"symbol"}`, "mode literal")
}
