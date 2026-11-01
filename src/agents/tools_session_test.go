package agents

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine"
)

// change is a two-file change: code.go gained a line, gone.go was deleted.
func toolsChange() (engine.ReviewRequest, *engine.Source) {
	request := engine.ReviewRequest{
		Identity:     engine.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)},
		ChangedFiles: []string{"code.go", "gone.go"},
		Lines:        []engine.ChangedLine{{Path: "code.go", Line: 2, Text: "\treturn a - b"}},
	}
	source := engine.NewSource(engine.Snapshot{
		Files:     map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a - b\n}\n")}},
		BaseFiles: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a + b\n}\n")}, "gone.go": {Mode: "100644", Content: []byte("package old\n")}},
	})
	return request, source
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

const finding = `{"path":"code.go","line":2,"title":"add subtracts","body":"add(2, 3) returns -1; every caller gets wrong sums.","severity":"P0","evidence":"return a - b"}`

func TestReadReportFinishYieldsAValidatedReportWithMeasuredCoverage(t *testing.T) {
	request, source := toolsChange()
	var events bytes.Buffer
	s := NewSession(source, request, nil, Limits{}, &events)
	if text := accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`); !strings.HasPrefix(text, "1\tfunc add") || !strings.Contains(text, "2\t\treturn a - b\n") || strings.Contains(text, "truncated") {
		t.Fatalf("read = %q", text)
	}
	if text := accept(t, s, "search", `{"side":"base","query":"a + b","path_prefix":""}`); text != "code.go:2\t\treturn a + b" {
		t.Fatalf("search = %q", text)
	}
	if text := accept(t, s, "report", finding); text != "recorded finding 1" {
		t.Fatalf("report = %q", text)
	}
	reject(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`, "still unread: gone.go")
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	if text := accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add and drops gone.go."}`); text != "finished: completed" || !s.Finished() {
		t.Fatalf("finish = %q", text)
	}
	report := s.Report()
	if err := engine.ValidateReport(request, report); err != nil {
		t.Fatal(err)
	}
	if report.Outcome != engine.Completed || report.Summary != "Changes add and drops gone.go." || strings.Join(report.ReviewedFiles, ",") != "code.go,gone.go" || len(report.Findings) != 1 || report.Findings[0].Evidence != "\treturn a - b" || report.Findings[0].Severity != engine.P0 {
		t.Fatalf("report = %+v", report)
	}
	recorded, err := ReadEvents(&events)
	if err != nil || len(recorded) != 4 || recorded[0].Type != "read" || recorded[0].End != 3 || recorded[1].Type != "finding" || recorded[1].Finding.Title != "add subtracts" || recorded[3].Type != "finish" || recorded[3].Outcome != engine.Completed {
		t.Fatalf("events = %+v %v", recorded, err)
	}
}

func TestWrongQuoteIsRefusedWithTheTrueLineAndTheRetryStoresIt(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(finding, "return a - b", "return a + b", 1), "line 2 is: \treturn a - b")
	reject(t, s, "finish", `{"outcome":"partial","reason":"stopping","summary":"Changes add."}`, "report on code.go:2 was refused and not retried")
	accept(t, s, "report", strings.Replace(finding, `"return a - b"`, `"  return a - b  "`, 1))
	if findings := s.Report().Findings; len(findings) != 1 || findings[0].Evidence != "\treturn a - b" {
		t.Fatalf("findings = %+v", findings)
	}
	accept(t, s, "finish", `{"outcome":"partial","reason":"gone.go not assessed","summary":"Changes add."}`)
	if report := s.Report(); report.Outcome != engine.Partial || report.Reason != "gone.go not assessed" || engine.ValidateReport(request, report) != nil {
		t.Fatalf("report = %+v", report)
	}
}

func TestNonCommentableLineIsRefusedWithTheCommentableOnes(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(finding, `"line":2`, `"line":1`, 1), "line 1 of code.go is not commentable; its commentable lines are 2. A removed behavior is reported on the nearest added line")
	reject(t, s, "report", strings.Replace(finding, `"code.go"`, `"other.go"`, 1), "other.go is not a changed file; the changed files are code.go, gone.go")
	reject(t, s, "report", strings.Replace(finding, `"P0"`, `"high"`, 1), "severity must be P0, P1 or P2")
	reject(t, s, "report", strings.Replace(finding, `"add subtracts"`, `"`+strings.Repeat("x", 121)+`"`, 1), "title must be 1 to 120 characters")
	if len(s.Report().Findings) != 0 {
		t.Fatal("a refused report was recorded")
	}
}

func TestDuplicateFindingIsRefusedByFingerprint(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "report", finding)
	reject(t, s, "report", strings.Replace(finding, "add subtracts", "Add   Subtracts", 1), "already recorded as finding 1")
	if len(s.Report().Findings) != 1 {
		t.Fatal("duplicate recorded")
	}
}

func TestReportNeedsTheFileReadFromHead(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"base","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", finding, "read code.go from head before reporting on it")
	accept(t, s, "read", `{"side":"head","path":"code.go","start":2,"count":1}`)
	accept(t, s, "report", finding)
}

func TestCompletedBecomesPartialWhenAFileWasWithheld(t *testing.T) {
	request, source := toolsChange()
	request.ChangedFiles = append(request.ChangedFiles, ".env")
	request.ExcludedFiles = []string{".env"}
	s := NewSession(source, request, []engine.Exclusion{{Path: ".env", Reason: "sensitive path"}}, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":200}`)
	if text := accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`); text != "finished: partial (.env was excluded and was not reviewed.)" {
		t.Fatalf("finish = %q", text)
	}
	report := s.Report()
	if report.Outcome != engine.Partial || report.Reason != ".env was excluded and was not reviewed." || engine.ValidateReport(request, report) != nil {
		t.Fatalf("report = %+v", report)
	}
	reject(t, s, "report", strings.Replace(finding, `"code.go"`, `".env"`, 1), ".env was withheld from this review")
}

func TestFinishRefusalsNameEverythingAndASecondFinishAbandonsTheRejectedReport(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(finding, `"line":2`, `"line":9`, 1), "not commentable")
	result := toolsCall(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`)
	if !result.IsError || !strings.Contains(result.Text, "report on code.go:9 was refused") || !strings.Contains(result.Text, "still unread: gone.go") {
		t.Fatalf("finish = %+v", result)
	}
	for _, arguments := range []string{`{"outcome":"done","reason":"","summary":"s"}`, `{"outcome":"partial","reason":"","summary":"s"}`, `{"outcome":"partial","reason":"r","summary":""}`, `{"outcome":"partial","reason":"r","summary":"` + strings.Repeat("s", 1001) + `"}`} {
		if result := toolsCall(t, s, "finish", arguments); !result.IsError || s.Finished() {
			t.Fatalf("finish %s accepted", arguments)
		}
	}
	accept(t, s, "finish", `{"outcome":"partial","reason":"gone.go skipped","summary":"Changes add."}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`)
	if report := s.Report(); report.Outcome != engine.Completed || engine.ValidateReport(request, report) != nil {
		t.Fatalf("last finish did not win: %+v", report)
	}
}

func TestAnUnfinishedSessionIsPartialAndKeepsAcceptedFindingsInTheEvents(t *testing.T) {
	request, source := toolsChange()
	var events bytes.Buffer
	s := NewSession(source, request, nil, Limits{}, &events)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "report", finding)
	report := s.Report()
	if report.Outcome != engine.Partial || report.Reason != "the reviewer did not finish" || len(report.Findings) != 1 || engine.ValidateReport(request, report) != nil {
		t.Fatalf("report = %+v", report)
	}
	// The run was killed mid-write: the complete lines survive, the cut one is dropped.
	events.WriteString(`{"type":"fin`)
	recorded, err := ReadEvents(&events)
	if err != nil || len(recorded) != 2 || recorded[1].Finding == nil || recorded[1].Finding.Evidence != "\treturn a - b" {
		t.Fatalf("events = %+v %v", recorded, err)
	}
	if _, err := ReadEvents(strings.NewReader("{\"type\":\"read\"}\nnot json\n{\"type\":\"finish\"}\n")); err == nil {
		t.Fatal("a malformed middle line was accepted")
	}
}

func TestBudgetAndArgumentsAreBounded(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{Calls: 1}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`, "budget of 1 tool calls is spent; call finish now")
	accept(t, s, "finish", `{"outcome":"partial","reason":"out of budget","summary":"Changes add."}`)
	for _, arguments := range []string{`{"side":"head","path":"code.go","path":"other","start":1,"count":1}`, `{"side":"head","path":"code.go","start":1,"count":1,"shell":"x"}`, `{"side":"head","path":"code.go","start":1,"count":1} {}`, `{"side":"head","path":"../code.go","start":1,"count":1}`, `{"side":"head","path":"code.go","start":1,"count":201}`, `{"side":"head","ſide":"base","path":"code.go","start":1,"count":1}`} {
		if result := toolsCall(t, NewSession(source, request, nil, Limits{}, nil), "read", arguments); !result.IsError {
			t.Fatalf("accepted %s", arguments)
		}
	}
	if result := toolsCall(t, NewSession(source, request, nil, Limits{}, nil), "shell", `{}`); !result.IsError || !strings.Contains(result.Text, "unknown tool") {
		t.Fatal("a host tool was available")
	}
	if result := toolsCall(t, s, "read", `{"side":"head","path":"`+strings.Repeat("x", maxArgumentBytes)+`","start":1,"count":1}`); !result.IsError || !strings.Contains(result.Text, "exceed") {
		t.Fatal("oversized arguments accepted")
	}
}

func TestReadAndSearchKeepTheirBoundsAndSayHowToContinue(t *testing.T) {
	request, _ := toolsChange()
	source := engine.NewSource(engine.Snapshot{Files: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte(strings.Repeat("x\n", 300))}}})
	s := NewSession(source, request, nil, Limits{}, nil)
	if text := accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`); !strings.HasSuffix(text, "200\tx\n[truncated: continue at start=201]") {
		t.Fatalf("read = %q", text[len(text)-60:])
	}
	if text := accept(t, s, "read", `{"side":"head","path":"code.go","start":301,"count":1}`); text != "[end of file]" {
		t.Fatalf("read past end = %q", text)
	}
	if text := accept(t, s, "search", `{"side":"head","query":"x","path_prefix":""}`); strings.Count(text, "\n") != 50 || !strings.HasSuffix(text, "[truncated: more matched than fit; narrow the query or path_prefix]") {
		t.Fatalf("search = %q", text)
	}
	if text := accept(t, s, "search", `{"side":"head","query":"nothing","path_prefix":""}`); text != "[no matches]" {
		t.Fatalf("search = %q", text)
	}
	if definitions := s.Definitions(); len(definitions) != 4 || !definitions[0].ReadOnly || !definitions[1].ReadOnly || definitions[2].ReadOnly || definitions[3].ReadOnly || definitions[2].Name != "report" || definitions[3].Name != "finish" {
		t.Fatalf("definitions = %+v", definitions)
	}
}

func TestOversizedReportIsAnUnresolvedRefusalLikeAnyOther(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	reject(t, s, "report", strings.Replace(finding, "add subtracts", strings.Repeat("x", maxArgumentBytes), 1), "exceed")
	reject(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`, "report with oversized arguments was refused and not retried")
	accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`)
}

// A report refused after finish was accepted in the same response withdraws the finish,
// so the model sees the refusal and finishes again instead of losing the report silently.
func TestRefusedReportAfterFinishWithdrawsTheFinish(t *testing.T) {
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	accept(t, s, "read", `{"side":"base","path":"gone.go","start":1,"count":1}`)
	accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`)
	reject(t, s, "report", strings.Replace(finding, "return a - b", "return a + b", 1), "evidence does not match")
	if s.Finished() || s.Report().Outcome != engine.Partial {
		t.Fatal("finish stood over a refused report")
	}
	accept(t, s, "report", finding)
	accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Changes add."}`)
	if report := s.Report(); !s.Finished() || report.Outcome != engine.Completed || len(report.Findings) != 1 {
		t.Fatalf("report = %+v", report)
	}
}

func TestBlankAddedLineIsRefusedAsAnAnchor(t *testing.T) {
	request, source := toolsChange()
	request.Lines = append(request.Lines, engine.ChangedLine{Path: "code.go", Line: 3, Text: "   "})
	source = engine.NewSource(engine.Snapshot{Files: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a - b\n   \n}\n")}}})
	s := NewSession(source, request, nil, Limits{}, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "report", strings.Replace(strings.Replace(finding, `"line":2`, `"line":3`, 1), `"return a - b"`, `""`, 1), "line 3 is blank; anchor on the nearest non-blank added line")
	accept(t, s, "report", finding)
	if report := s.Report(); len(report.Findings) != 1 || engine.ValidateReport(request, report) != nil {
		t.Fatalf("report = %+v", report)
	}
}

// A nonempty file whose line cannot be returned is never reviewed: the read of that
// line is refused and the end-of-file after it counts for nothing, so completed is
// refused and the review ends partial with a reason.
func TestEndOfFileAfterAnUnreturnableLineIsNotCoverage(t *testing.T) {
	request, _ := toolsChange()
	request.ChangedFiles = []string{"code.go", "long.go"}
	source := engine.NewSource(engine.Snapshot{Files: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("x\n")}, "long.go": {Mode: "100644", Content: []byte(strings.Repeat("x", 65<<10) + "\n")}}})
	var events bytes.Buffer
	s := NewSession(source, request, nil, Limits{}, &events)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "read", `{"side":"head","path":"long.go","start":1,"count":200}`, "continue at start=2")
	if text := accept(t, s, "read", `{"side":"head","path":"long.go","start":2,"count":200}`); text != "[end of file]" {
		t.Fatalf("read = %q", text)
	}
	reject(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Adds long.go."}`, "still unread: long.go")
	accept(t, s, "finish", `{"outcome":"partial","reason":"long.go has a line too long to read.","summary":"Adds long.go."}`)
	if report := s.Report(); strings.Join(report.ReviewedFiles, ",") != "code.go" || report.Outcome != engine.Partial || engine.ValidateReport(request, report) != nil {
		t.Fatalf("report = %+v", report)
	}
	if recorded, err := ReadEvents(&events); err != nil || len(recorded) != 2 || recorded[0].Path != "code.go" || recorded[1].Type != "finish" {
		t.Fatalf("events = %+v %v", recorded, err)
	}
}

func TestEmptyChangedFileCountsAsReadAtEndOfFile(t *testing.T) {
	request, _ := toolsChange()
	request.ChangedFiles = []string{"code.go", "empty.go"}
	source := engine.NewSource(engine.Snapshot{Files: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("x\n")}, "empty.go": {Mode: "100644"}}})
	var events bytes.Buffer
	s := NewSession(source, request, nil, Limits{}, &events)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":200}`)
	reject(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Adds empty.go."}`, "still unread: empty.go")
	if text := accept(t, s, "read", `{"side":"head","path":"empty.go","start":1,"count":1}`); text != "[end of file]" {
		t.Fatalf("read = %q", text)
	}
	accept(t, s, "finish", `{"outcome":"completed","reason":"","summary":"Adds empty.go."}`)
	if report := s.Report(); strings.Join(report.ReviewedFiles, ",") != "code.go,empty.go" || engine.ValidateReport(request, report) != nil {
		t.Fatalf("report = %+v", report)
	}
	if recorded, err := ReadEvents(&events); err != nil || len(recorded) != 3 || recorded[1].Path != "empty.go" || recorded[1].End != 0 {
		t.Fatalf("events = %+v %v", recorded, err)
	}
}
