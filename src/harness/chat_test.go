package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// reviewInput supplies a frozen disclosed change, not evaluator labels or a model call.
func reviewInput() (report.Request, *capture.Source) {
	r := report.Request{Identity: report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}, ChangedFiles: []string{"code.go"}, Lines: []report.ChangedLine{{Path: "code.go", Line: 1, Text: "after"}}}
	s := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("after\n")}}, Diffs: map[string]string{"code.go": "--- /dev/null\n+++ b/code.go\n@@ -0,0 +1 @@\n+after\n"}})
	return r, s
}

// The scripted model's calls.
const (
	readHead   = `{"side":"head","path":"code.go","start":1,"count":200}`
	searchHead = `{"side":"head","query":"after","path_prefix":""}`
	finishDone = `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"The change edits code.go."}`
	finishOne  = `{"new_findings":1,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"The change edits code.go."}`
)

func reportArgs(evidence string) string {
	return `{"side":"head","path":"code.go","line":1,"title":"Example defect","body":"Example failure conditions","severity":"P1","evidence":"` + evidence + `","support":null}`
}

// chatTurn is a Chat Completions reply asking for calls, with usage.
func chatTurn(calls ...call) string {
	list := make([]map[string]any, len(calls))
	for i, c := range calls {
		list[i] = map[string]any{"id": c.ID, "type": "function", "function": map[string]string{"name": c.Name, "arguments": c.Arguments}}
	}
	data, _ := json.Marshal(map[string]any{"model": "reported-model", "choices": []any{map[string]any{"finish_reason": "tool_calls", "delta": map[string]any{"role": "assistant", "content": "", "tool_calls": list}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5}})
	return "data: " + string(data) + "\n\ndata: [DONE]\n\n"
}

// chatText is a Chat Completions reply that stops with text.
func chatText(text string) string {
	data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "delta": map[string]any{"role": "assistant", "content": text}}}})
	return "data: " + string(data) + "\n\ndata: [DONE]\n\n"
}

// replay serves scripted SSE turns on loopback and records the worker's requests.
func replay(t *testing.T, config Config, turns ...string) (engine.Result, [][]byte) {
	t.Helper()
	request, source := reviewInput()
	return replayInput(t, config, request, source, turns...)
}

// replayInput accepts a custom captured change for context and evidence tests.
func replayInput(t *testing.T, config Config, request report.Request, source *capture.Source, turns ...string) (engine.Result, [][]byte) {
	t.Helper()
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if r.Header.Get("x-opencode-session") != "" {
			t.Error("session header sent to unrelated endpoint")
		}
		if err != nil || r.URL.Path != "/gateway" || r.Method != "POST" || r.Header.Get("Accept") != "text/event-stream" {
			t.Error("unexpected provider request", err)
			return
		}
		if config.Protocol == Messages {
			if r.Header.Get("X-Api-Key") != "fake" || r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
				t.Error("wrong Messages headers")
			}
		} else if r.Header.Get("Authorization") != "Bearer fake" {
			t.Error("wrong Chat authorization")
		}
		if len(bodies) >= len(turns) {
			t.Error("unexpected extra turn")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(turns[len(bodies)]))
		bodies = append(bodies, body)
	}))
	config.Endpoint, config.Model, config.APIKey = server.URL+"/gateway", "chosen-model", "fake"
	client, err := New(config)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	result := client.Run(t.Context(), request, source, nil)
	server.Close()
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
	return result, bodies
}

// chatMessages decodes the transcript sent to the next provider turn.
func chatMessages(t *testing.T, body []byte) []struct{ Role, Content string } {
	t.Helper()
	var req struct {
		Messages []struct{ Role, Content string }
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) < 2 {
		t.Fatalf("invalid transcript: %v", err)
	}
	return req.Messages
}

func TestOldSourceLeavesContextWithoutLosingCoverage(t *testing.T) {
	request, _ := reviewInput()
	data := "after\n" + strings.Repeat("x", 51000) + "\n"
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Content: []byte(data)}}})
	r, bodies := replayInput(t, Config{}, request, source,
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "read", readHead}, call{"3", "read", readHead}, call{"4", "read", readHead}),
		chatTurn(call{"5", "report", reportArgs("after")}, call{"6", "finish", finishOne}))
	if !r.Concluded || len(bodies) != 3 || len(r.Report.Findings) != 1 {
		t.Fatalf("review: %+v", r)
	}
	last := chatMessages(t, bodies[2])
	if len(last) != 8 || !strings.Contains(last[3].Content, "Older source omitted") {
		t.Fatal("earliest result was not compacted")
	}
	for _, item := range last[5:] {
		if item.Role != "tool" || len(item.Content) < 51000 {
			t.Fatal("latest batch lost source")
		}
	}
}

func TestChatReplaysReadsAndRefusals(t *testing.T) {
	r, bodies := replay(t, Config{},
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "report", reportArgs("invented")}),
		chatTurn(call{"3", "report", reportArgs("after")}, call{"4", "finish", finishOne}))
	if !r.Concluded || r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 || r.Report.Findings[0].Evidence != "after" {
		t.Fatalf("review: %+v", r)
	}
	if !r.Stats.UsageKnown || r.Stats.PromptTokens != 30 || r.Stats.CompletionTokens != 15 || r.Stats.ReportedModel != "reported-model" {
		t.Fatalf("stats: %+v", r.Stats)
	}
	var request struct {
		Store    *bool
		Limit    int  `json:"max_completion_tokens"`
		OldLimit *int `json:"max_tokens"`
		Stream   bool
		Tools    []struct{ Function struct{ Strict bool } }
	}
	if err := json.Unmarshal(bodies[0], &request); err != nil || request.Store == nil || *request.Store || request.Limit != 4096 || request.OldLimit != nil || !request.Stream || len(request.Tools) != 5 {
		t.Fatalf("chat settings: %+v (%v)", request, err)
	}
	for _, tool := range request.Tools {
		if !tool.Function.Strict {
			t.Fatal("missing strict function schema")
		}
	}
	first := chatMessages(t, bodies[0])
	if !strings.HasSuffix(first[0].Content, environment) || !strings.Contains(first[1].Content, `"added":["1"]`) || !strings.Contains(first[1].Content, "+after") || strings.Contains(first[1].Content, `"lines"`) {
		t.Fatalf("brief: %v", first)
	}
	last := chatMessages(t, bodies[2])
	if last[3].Content != "1\tafter" || !strings.Contains(last[5].Content, "error: evidence does not match") {
		t.Fatalf("tool results: %v", last)
	}
}

func TestReadResultsReachTheModelBeforeReportOrFinish(t *testing.T) {
	r, bodies := replay(t, Config{},
		chatTurn(call{"1", "read", readHead}, call{"2", "report", reportArgs("after")}, call{"3", "finish", finishDone}),
		chatTurn(call{"4", "report", reportArgs("after")}, call{"5", "finish", finishOne}))
	if len(bodies) != 2 || r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 {
		t.Fatalf("review: %+v", r)
	}
	msg := chatMessages(t, bodies[1])
	if msg[3].Content != "1\tafter" || !strings.HasPrefix(msg[4].Content, "error:") || !strings.HasPrefix(msg[5].Content, "error:") {
		t.Fatalf("tool replies: %v", msg)
	}
}

func TestRefusedReportWithdrawsEveryFinishInItsTurn(t *testing.T) {
	r, bodies := replay(t, Config{},
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "finish", finishDone}, call{"3", "report", reportArgs("wrong")}, call{"4", "report", reportArgs("after")}, call{"5", "finish", finishDone}),
		chatTurn(call{"6", "finish", finishOne}))
	if len(bodies) != 3 || r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 || strings.Count(string(bodies[2]), "finish withdrawn") != 2 || strings.Count(r.Log, `"type":"finish"`) != 1 {
		t.Fatalf("review: %+v", r)
	}
}

// A second finish must not override a partial verdict in the same response.
func TestConflictingFinishesLeaveTheReviewOpen(t *testing.T) {
	r, _ := replay(t, Config{MaxRequests: 2},
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "finish", `{"new_findings":0,"outcome":"partial","reason":"need context","title":"Update the example behavior","summary":"Still investigating."}`}, call{"3", "finish", finishDone}))
	if r.Concluded || r.Report.Outcome != report.Partial || r.Report.Summary != "" || strings.Contains(r.Log, `"type":"finish"`) {
		t.Fatalf("conflicting finishes: %+v", r)
	}
}

func TestLastTurnIncludesCoverageAndRemainingBudget(t *testing.T) {
	r, bodies := replay(t, Config{MaxRequests: 2, MaxToolCalls: 2}, chatTurn(call{"1", "read", readHead}), chatTurn(call{"2", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 2 || !strings.Contains(string(bodies[1]), "requests=1, tool calls=1. 1 of 1 admitted changed files fully inspected") {
		t.Fatalf("missing budget notice: %+v", r)
	}
}

func TestProseRecoveryRequiresAToolOnlyOnTheNextChatTurn(t *testing.T) {
	r, bodies := replay(t, Config{}, chatText("I will check."), chatTurn(call{"1", "read", readHead}), chatTurn(call{"2", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 3 {
		t.Fatalf("expected recovery, got %+v", r)
	}
	for i, body := range bodies {
		var request struct {
			Choice string `json:"tool_choice"`
		}
		if err := json.Unmarshal(body, &request); err != nil || (request.Choice == "required") != (i == 1) {
			t.Fatalf("turn %d choice %q, err %v", i, request.Choice, err)
		}
	}
}

func TestProseGetsOneReminder(t *testing.T) {
	r, bodies := replay(t, Config{}, chatTurn(call{"1", "read", readHead}), chatText("Looks fine."), chatText("Done."))
	if r.Concluded || r.Report.Outcome != report.Partial || len(bodies) != 3 || !strings.Contains(string(bodies[2]), reminder) {
		t.Fatalf("review: %+v", r)
	}
}

func TestInterruptedChatKeepsOnlyEarlierFindings(t *testing.T) {
	finish := chatTurn(call{"3", "finish", finishDone})
	for name, end := range map[string]string{
		"truncated":  strings.Replace(finish, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1),
		"refused":    strings.Replace(finish, `"delta":{`, `"delta":{"refusal":"no",`, 1),
		"malformed":  "data: {\n\n",
		"oversized":  ":" + strings.Repeat("x", maxResponseBytes) + "\n\n" + finish,
		"unfinished": strings.Replace(finish, `"finish_reason":"tool_calls"`, `"finish_reason":null`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := replay(t, Config{}, chatTurn(call{"1", "read", readHead}), chatTurn(call{"2", "report", reportArgs("after")}), end)
			if name == "truncated" && r.Report.Reason != "Provider reached the completion token limit" {
				t.Fatalf("lost stop reason: %s", r.Report.Reason)
			}
			if r.Report.Outcome != report.Partial || len(r.Report.Findings) != 1 || r.Concluded {
				t.Fatalf("interrupted: %+v", r)
			}
		})
	}
}

func TestInvalidBatchNeverExecutesItsFirstCall(t *testing.T) {
	first := call{"1", "read", readHead}
	for name, last := range map[string]call{
		"duplicate id":       first,
		"duplicate argument": {"2", "finish", `{"outcome":"partial","outcome":"completed"}`},
		"malformed":          {"2", "read", "["},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := replay(t, Config{}, chatTurn(first, last))
			if r.Report.Outcome != report.Failed || r.Stats.ToolCalls != 0 {
				t.Fatalf("review: %+v", r)
			}
		})
	}
}

func TestReviewBudgets(t *testing.T) {
	read := chatTurn(call{"1", "read", readHead})
	r, _ := replay(t, Config{MaxRequests: 1}, read)
	if r.Report.Outcome != report.Partial || !strings.Contains(r.Report.Reason, "budget") || r.Stats.Requests != 1 {
		t.Fatal(r.Report)
	}
	r, _ = replay(t, Config{MaxToolCalls: 1}, chatTurn(call{"1", "read", readHead}, call{"2", "search", searchHead}))
	if r.Report.Outcome != report.Failed || r.Stats.ToolCalls != 0 {
		t.Fatal(r.Report)
	}
}

func TestOversizedInputFailsBeforeDisclosure(t *testing.T) {
	request, source := reviewInput()
	request.Instructions = strings.Repeat("x", maxRequestBytes+1)
	client, err := New(Config{Endpoint: "http://127.0.0.1:1/chat", Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	r := client.Run(t.Context(), request, source, nil)
	if r.Report.Outcome != report.Failed || r.Stats.Requests != 0 {
		t.Fatal(r.Report)
	}
}

func TestProviderRedirectsAndErrorsStayPrivate(t *testing.T) {
	request, source := reviewInput()
	for _, status := range []int{302, 401, 429, 500} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(status)
			fmt.Fprint(w, "private response")
		}))
		client, err := New(Config{Endpoint: server.URL, Model: "test", APIKey: "fake-key"})
		if err != nil {
			t.Fatal(err)
		}
		result := client.Run(t.Context(), request, source, nil)
		server.Close()
		data, _ := json.Marshal(result)
		if calls.Load() != 1 || result.Report.Outcome != report.Failed || strings.Contains(string(data)+result.Log, "private response") || strings.Contains(string(data)+result.Log, "fake-key") {
			t.Fatalf("status %d: %+v", status, result)
		}
	}
}

func TestCancellationStopsWorkerDuringStream(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			t.Error("worker left stream open")
		}
	}))
	defer server.Close()
	client, err := New(Config{Endpoint: server.URL, Model: "test", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	r := client.Run(ctx, request, source, nil)
	if r.Report.Outcome != report.Cancelled {
		t.Fatal(r.Report)
	}
}
