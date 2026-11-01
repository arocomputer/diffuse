package agents

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
)

// roundTripFunc exercises the real HTTP protocol without opening network sockets.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// reviewInput supplies a frozen disclosed change, not evaluator labels or a model call.
func reviewInput() (engine.ReviewRequest, *engine.Source) {
	r := engine.ReviewRequest{Identity: engine.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}, ChangedFiles: []string{"code.go"}, Lines: []engine.ChangedLine{{Path: "code.go", Line: 1, Text: "after"}}}
	s := engine.NewSource(engine.Snapshot{Files: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("after\n")}}, BaseFiles: map[string]engine.File{"code.go": {Mode: "100644", Content: []byte("before\n")}}})
	return r, s
}

// response wraps fake provider JSON in the same bounded-body path as real requests.
func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

// The scripted model's calls.
const (
	readHead   = `{"side":"head","path":"code.go","start":1,"count":200}`
	searchHead = `{"side":"head","query":"after","path_prefix":""}`
	finishDone = `{"outcome":"completed","reason":"","summary":"The change edits code.go."}`
)

func reportArgs(evidence string) string {
	return `{"path":"code.go","line":1,"title":"Example defect","body":"Example failure conditions","severity":"P1","evidence":"` + evidence + `"}`
}

// chatTurn is a Chat Completions reply asking for calls, with usage.
func chatTurn(calls ...call) string {
	list := make([]map[string]any, len(calls))
	for i, c := range calls {
		list[i] = map[string]any{"id": c.id, "type": "function", "function": map[string]string{"name": c.name, "arguments": c.arguments}}
	}
	data, _ := json.Marshal(map[string]any{"model": "reported-model", "choices": []any{map[string]any{"finish_reason": "tool_calls", "message": map[string]any{"role": "assistant", "content": "", "tool_calls": list}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5}})
	return string(data)
}

// chatText is a Chat Completions reply that stops with text.
func chatText(text string) string {
	data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}}})
	return string(data)
}

// scripted replays replies in order and keeps every request body for assertions.
type scripted struct {
	t       *testing.T
	replies []string
	bodies  []chatRequest
	raw     [][]byte
}

func (s *scripted) RoundTrip(r *http.Request) (*http.Response, error) {
	data, _ := io.ReadAll(r.Body)
	var body chatRequest
	if err := json.Unmarshal(data, &body); err != nil {
		s.t.Fatal("request is not a chat request", err)
	}
	s.bodies = append(s.bodies, body)
	s.raw = append(s.raw, data)
	if len(s.replies) == 0 {
		s.t.Fatal("more requests than scripted replies")
	}
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return response(reply), nil
}

func TestChatToolLoopReadsReportsAndFinishesWithMeasuredCoverage(t *testing.T) {
	request, source := reviewInput()
	transport := &scripted{t: t, replies: []string{
		chatTurn(call{"read-1", "read", readHead}, call{"escape-1", "read", `{"side":"head","path":"/etc/passwd","start":1,"count":20}`}),
		chatTurn(call{"report-1", "report", reportArgs("invented")}),
		chatTurn(call{"report-2", "report", reportArgs("  after ")}, call{"finish-1", "finish", finishDone}),
	}}
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/v1/chat/completions", Model: "chosen-model", APIKey: "test-provider-key", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if err := engine.ValidateReport(request, result.Report); err != nil {
		t.Fatal(err)
	}
	report := result.Report
	if report.Outcome != engine.Completed || strings.Join(report.ReviewedFiles, ",") != "code.go" || len(report.Findings) != 1 || report.Findings[0].Evidence != "after" || report.Findings[0].Severity != engine.P1 || report.Summary != "The change edits code.go." {
		t.Fatalf("report = %+v", report)
	}
	if result.Stats.Requests != 3 || result.Stats.ToolCalls != 5 || result.Stats.PromptTokens != 30 || !result.Stats.UsageKnown || result.Stats.ReportedModel != "reported-model" {
		t.Fatalf("stats = %+v", result.Stats)
	}
	first := transport.bodies[0]
	if first.Model != "chosen-model" || first.Store || first.MaxCompletionTokens != 4096 || !strings.HasPrefix(first.Messages[0].Content, "You review a set of changes") || !strings.HasSuffix(first.Messages[0].Content, environment) {
		t.Fatalf("first request = %+v", first)
	}
	if user := first.Messages[1].Content; !strings.HasPrefix(user, `{"request":`) || !strings.HasSuffix(user, closing) || !strings.Contains(user, `"text":"after"`) {
		t.Fatalf("user message = %q", user)
	}
	if tools := string(first.Tools); !strings.Contains(tools, `"strict":true`) || strings.Count(tools, `"name":"`) != 4 || strings.Contains(string(transport.raw[0]), "response_format") || strings.Contains(string(transport.raw[0]), "test-provider-key") {
		t.Fatalf("tools = %s", tools)
	}
	second := transport.bodies[1].Messages
	if len(second) != 5 || second[3].Content != "1\tafter" || !strings.HasPrefix(second[4].Content, "error: ") || !strings.Contains(second[4].Content, "not admitted") {
		t.Fatalf("tool results = %+v", second)
	}
	if third := transport.bodies[2].Messages; third[len(third)-1].Content != "error: evidence does not match; line 1 is: after" {
		t.Fatalf("refusal = %q", third[len(third)-1].Content)
	}
}

// A report refused after finish in the same response withdraws the finish: the loop
// goes on, the model sees the refusal and finishes again.
func TestRefusedReportAfterFinishInOneResponseKeepsTheLoopGoing(t *testing.T) {
	request, source := reviewInput()
	transport := &scripted{t: t, replies: []string{
		chatTurn(call{"read-1", "read", readHead}, call{"finish-1", "finish", finishDone}, call{"report-1", "report", reportArgs("invented")}),
		chatTurn(call{"report-2", "report", reportArgs("after")}, call{"finish-2", "finish", finishDone}),
	}}
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/v1/chat/completions", Model: "m", APIKey: "k", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	result := client.Run(context.Background(), request, source, nil)
	if result.Stats.Requests != 2 || result.Report.Outcome != engine.Completed || len(result.Report.Findings) != 1 || engine.ValidateReport(request, result.Report) != nil {
		t.Fatalf("result = %+v", result)
	}
}

// A refused report in the same response as a finish is never lost, even when a later
// accepted report resolves it: the finish is withdrawn and answered as such, the model
// gets every result back and the run goes on until it finishes again.
func TestARefusedReportKeepsAnyFinishInItsResponseFromEndingTheRun(t *testing.T) {
	request, source := reviewInput()
	transport := &scripted{t: t, replies: []string{
		chatTurn(call{"read-1", "read", readHead}),
		chatTurn(call{"finish-1", "finish", finishDone}, call{"report-1", "report", reportArgs("invented")}, call{"report-2", "report", reportArgs("after")}, call{"finish-2", "finish", finishDone}),
		chatTurn(call{"finish-3", "finish", finishDone}),
	}}
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/v1/chat/completions", Model: "m", APIKey: "k", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	result := client.Run(context.Background(), request, source, nil)
	if result.Stats.Requests != 3 || result.Report.Outcome != engine.Completed || len(result.Report.Findings) != 1 || engine.ValidateReport(request, result.Report) != nil {
		t.Fatalf("result = %+v", result)
	}
	third := transport.bodies[2].Messages
	var answers []string
	for _, m := range third[len(third)-4:] {
		answers = append(answers, m.ToolCallID+": "+m.Content)
	}
	want := []string{
		"finish-1: error: finish withdrawn: a report in this response was refused; correct or abandon it, then call finish again",
		"report-1: error: evidence does not match; line 1 is: after",
		"report-2: recorded finding 1",
		"finish-2: error: finish withdrawn: a report in this response was refused; correct or abandon it, then call finish again",
	}
	if strings.Join(answers, "\n") != strings.Join(want, "\n") {
		t.Fatalf("results returned to the model:\n%s", strings.Join(answers, "\n"))
	}
}

func TestProseWithoutFinishGetsOneReminderThenEndsPartialOrFailed(t *testing.T) {
	request, source := reviewInput()
	transport := &scripted{t: t, replies: []string{
		chatTurn(call{"read-1", "read", readHead}, call{"report-1", "report", reportArgs("after")}),
		chatText("Looks fine to me."),
		chatText("Done."),
	}}
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != engine.Partial || result.Report.Reason != "the reviewer did not finish" || len(result.Report.Findings) != 1 || result.Stats.Requests != 3 || engine.ValidateReport(request, result.Report) != nil {
		t.Fatalf("result = %+v", result.Report)
	}
	if last := transport.bodies[2].Messages; last[len(last)-2].Content != "Looks fine to me." || last[len(last)-1].Role != "user" || last[len(last)-1].Content != reminder {
		t.Fatalf("reminder turn = %+v", last[len(last)-2:])
	}
	transport.replies = []string{chatText("Looks fine."), chatText("Still fine.")}
	if result := client.Run(context.Background(), request, source, nil); result.Report.Outcome != engine.Failed || len(result.Report.Findings) != 0 || engine.ValidateReport(request, result.Report) != nil {
		t.Fatalf("a run that read nothing must fail: %+v", result.Report)
	}
}

func TestProviderFailureAfterReadsKeepsAcceptedFindingsAsPartial(t *testing.T) {
	request, source := reviewInput()
	turns := 0
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		turns++
		if turns == 1 {
			return response(chatTurn(call{"read-1", "read", readHead}, call{"report-1", "report", reportArgs("after")})), nil
		}
		return &http.Response{StatusCode: 500, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("down"))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != engine.Partial || len(result.Report.Findings) != 1 || result.Stats.Requests != 2 || engine.ValidateReport(request, result.Report) != nil {
		t.Fatalf("result = %+v", result.Report)
	}
}

func TestInvalidOrTruncatedProviderResultsNeverBecomeCleanReviews(t *testing.T) {
	request, source := reviewInput()
	for name, body := range map[string]string{
		"truncated":      `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"{}"}}]}`,
		"refused":        `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","refusal":"no","content":"{}"}}]}`,
		"duplicate JSON": `{"choices":[],"choices":[]}`,
		"oversized":      strings.Repeat("x", maxResponseBytes+1),
		"malformed":      `{"choices":`,
		"empty choices":  `{"choices":[]}`,
		"prose":          chatText("No issues."),
	} {
		t.Run(name, func(t *testing.T) {
			client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(body), nil })})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			result := client.Run(context.Background(), request, source, nil)
			if result.Report.Outcome != engine.Failed || result.Report.Reason == "" || len(result.Report.Findings) != 0 {
				t.Fatal("invalid result became publishable", result)
			}
			if err := engine.ValidateReport(request, result.Report); err != nil {
				t.Fatal("failure report is invalid", err)
			}
		})
	}
}

func TestRequestBudgetAndCancellationStopInvestigation(t *testing.T) {
	request, source := reviewInput()
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", MaxRequests: 1, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(chatTurn(call{"one", "search", searchHead})), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != engine.Failed || result.Stats.Requests != 1 || !strings.Contains(result.Report.Reason, "budget") {
		t.Fatal("request limit ignored", result)
	}
	client.http.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(chatTurn(call{"one", "read", readHead})), nil
	})
	if result = client.Run(context.Background(), request, source, nil); result.Report.Outcome != engine.Partial || strings.Join(result.Report.ReviewedFiles, ",") != "code.go" {
		t.Fatal("a budget run that read a file must be partial with its coverage", result.Report)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result = client.Run(ctx, request, source, nil)
	if result.Report.Outcome != engine.Cancelled || result.Stats.Requests != 0 {
		t.Fatal("pre-cancelled review made a request", result)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	result = client.Run(ctx, request, source, nil)
	if result.Report.Outcome != engine.Cancelled || len(result.Report.Findings) != 0 {
		t.Fatal("in-flight cancellation lost", result)
	}
}

func TestToolBudgetAndDuplicateCallIDsFailClosed(t *testing.T) {
	request, source := reviewInput()
	same := call{"same-id", "search", searchHead}
	for _, test := range []struct {
		name         string
		budget       int
		calls        []call
		wantRequests int
	}{
		{"budget", 1, []call{same, {"other-id", "search", searchHead}}, 1},
		{"duplicate ID in one response", 64, []call{same, same}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", MaxToolCalls: test.budget, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return response(chatTurn(test.calls...)), nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			result := client.Run(context.Background(), request, source, nil)
			if result.Report.Outcome != engine.Failed || result.Stats.Requests != test.wantRequests || len(result.Report.Findings) != 0 {
				t.Fatal("unsafe tool execution continued", result)
			}
		})
	}
}

// A finish accepted before a malformed call in the same response must not leave the run
// looking complete: the dropped call could have been a finding.
func TestFinishBeforeAMalformedCallDoesNotCompleteTheReview(t *testing.T) {
	request, source := reviewInput()
	transport := &scripted{t: t, replies: []string{
		chatTurn(call{"read-1", "read", readHead}),
		chatTurn(call{"dup", "finish", finishDone}, call{"dup", "report", reportArgs("after")}),
	}}
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome == engine.Completed {
		t.Fatalf("report = %+v", result.Report)
	}
}

// Compatible servers number calls per response and may report "stop" with tool calls.
func TestPerResponseCallIDsAndStopWithToolCallsContinueInvestigation(t *testing.T) {
	request, source := reviewInput()
	turns := 0
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		turns++
		if turns <= 2 {
			return response(strings.Replace(chatTurn(call{"call_0", "search", searchHead}), `"finish_reason":"tool_calls"`, `"finish_reason":"stop"`, 1)), nil
		}
		return response(chatTurn(call{"call_0", "read", readHead}, call{"call_1", "finish", finishDone})), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if result := client.Run(context.Background(), request, source, nil); result.Report.Outcome != engine.Completed || result.Stats.ToolCalls != 4 {
		t.Fatal("compatible tool turns were rejected", result.Report)
	}
}

func TestOversizedInputFailsBeforeDisclosure(t *testing.T) {
	request, source := reviewInput()
	request.Lines[0].Text = strings.Repeat("x", maxRequestBytes+1)
	client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("over-limit source disclosed"); return nil, nil })})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != engine.Failed || result.Stats.Requests != 0 {
		t.Fatal("input budget was not enforced", result)
	}
}

func TestProviderRedirectsAndErrorsDoNotLeakCredentialsOrBodies(t *testing.T) {
	request, source := reviewInput()
	for _, status := range []int{302, 401, 429, 500} {
		calls := 0
		client, err := NewDiffuse(DiffuseConfig{Endpoint: "https://model.example/chat", Model: "model", APIKey: "fake-key", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.example/chat"}}, Body: io.NopCloser(strings.NewReader("echoed-secret-body"))}, nil
		})})
		if err != nil {
			t.Fatal(err)
		}
		result := client.Run(context.Background(), request, source, nil)
		client.Close()
		data, _ := json.Marshal(result)
		if calls != 1 || result.Report.Outcome != engine.Failed || result.Stats.UsageKnown || strings.Contains(string(data), "echoed-secret-body") || strings.Contains(string(data), "fake-key") {
			t.Fatal("redirect, retry or error disclosure", result)
		}
	}
}

func TestProfileIsExplicitBoundedAndCredentialIndependent(t *testing.T) {
	for _, endpoint := range []string{"http://remote.example/chat", "http://localhost/chat", "https://user:secret@model.example/chat", "https://model.example/chat?key=secret", "https://model.example/chat#fragment", "/chat"} {
		if _, err := NewDiffuse(DiffuseConfig{Endpoint: endpoint, Model: "model"}); err == nil {
			t.Fatal("accepted unsafe endpoint", endpoint)
		}
	}
	for _, config := range []DiffuseConfig{{MaxRequests: -1}, {MaxToolCalls: 513}, {Timeout: time.Nanosecond}, {MaxCompletionTokens: 16385}} {
		config.Endpoint, config.Model = "https://model.example/chat", "model"
		if _, err := NewDiffuse(config); err == nil {
			t.Fatal("accepted invalid limits")
		}
	}
	a, err := NewDiffuse(DiffuseConfig{Endpoint: "http://127.0.0.1:8000/v1/chat/completions", Model: "local"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := NewDiffuse(DiffuseConfig{Endpoint: a.config.Endpoint, Model: "local", APIKey: "other-key"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	c, err := NewDiffuse(DiffuseConfig{Endpoint: a.config.Endpoint, Model: "local", MaxRequests: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if a.profile.Digest != b.profile.Digest || a.profile.Digest == c.profile.Digest {
		t.Fatal("profile identity does not distinguish scope from credentials")
	}
	// The digest follows the instructions, so a changed prompt is a different reviewer.
	original := engine.Instructions
	engine.Instructions += "\nBe brief."
	d, err := NewDiffuse(DiffuseConfig{Endpoint: a.config.Endpoint, Model: "local"})
	engine.Instructions = original
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.profile.Digest == a.profile.Digest {
		t.Fatal("profile identity ignores the instructions")
	}
}
