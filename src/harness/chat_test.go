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
	"github.com/arocomputer/diffuse/src/harness/tools"
)

func reviewInput() (report.Request, *capture.Source) {
	r := report.Request{Identity: report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}, ChangedFiles: []string{"code.go"}, Lines: []report.ChangedLine{{Path: "code.go", Line: 1, Text: "after"}}}
	s := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("after\n")}}, Diffs: map[string]string{"code.go": "--- /dev/null\n+++ b/code.go\n@@ -0,0 +1 @@\n+after\n"}})
	return r, s
}

const (
	readHead   = `{"side":"head","path":"code.go","start":1,"count":200}`
	searchHead = `{"side":"head","query":"after","path_prefix":""}`
	finishDone = `{"new_findings":0,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"The change edits code.go."}`
	finishOne  = `{"new_findings":1,"outcome":"completed","reason":"","title":"Update the example behavior","summary":"The change edits code.go."}`
)

func reportArgs(evidence string) string {
	return `{"side":"head","path":"code.go","line":1,"title":"Example defect","body":"Example failure conditions","severity":"P1","evidence":"` + evidence + `","support":null}`
}

func chatTurn(calls ...call) string {
	list := make([]map[string]any, len(calls))
	for i, c := range calls {
		list[i] = map[string]any{"id": c.ID, "type": "function", "function": map[string]string{"name": c.Name, "arguments": c.Arguments}}
	}
	data, _ := json.Marshal(map[string]any{"model": "reported-model", "choices": []any{map[string]any{"finish_reason": "tool_calls", "delta": map[string]any{"role": "assistant", "content": "", "tool_calls": list}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5}})
	return "data: " + string(data) + "\n\ndata: [DONE]\n\n"
}

func chatText(text string) string {
	data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "delta": map[string]any{"role": "assistant", "content": text}}}})
	return "data: " + string(data) + "\n\ndata: [DONE]\n\n"
}

func replay(t *testing.T, config Config, turns ...string) (engine.Result, [][]byte) {
	t.Helper()
	request, source := reviewInput()
	return replayInput(t, config, request, source, turns...)
}

func replayInput(t *testing.T, config Config, request report.Request, source *capture.Source, turns ...string) (engine.Result, [][]byte) {
	t.Helper()
	return replayActivity(t, config, request, source, nil, turns...)
}

func replayActivity(t *testing.T, config Config, request report.Request, source *capture.Source, show func(Activity), turns ...string) (engine.Result, [][]byte) {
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
	result := client.WithActivity(show).Run(t.Context(), request, source)
	server.Close()
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
	return result, bodies
}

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
	data := "after\n" + strings.Repeat("x", 51000) + "\n" + strings.Repeat("y", 51000) + "\n"
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Content: []byte(data)}},
		Diffs: map[string]string{"code.go": "@@ -0,0 +1 @@\n+after\n"}})
	const large = `{"side":"head","path":"code.go","start":2,"count":1}`
	r, bodies := replayInput(t, Config{}, request, source,
		chatTurn(call{"1", "read", `{"side":"head","path":"code.go","start":1,"count":1}`}),
		chatTurn(call{"2", "read", large}, call{"3", "read", strings.Replace(large, `"start":2`, `"start":3`, 1)}),
		chatTurn(call{"5", "report", reportArgs("after")}, call{"6", "finish", finishOne}))
	if !r.Concluded || len(bodies) != 3 || len(r.Report.Findings) != 1 {
		t.Fatalf("review: %+v", r)
	}
	last := chatMessages(t, bodies[2])
	if len(last) < 7 || strings.Contains(last[1].Content, "+after") || !strings.Contains(last[3].Content, "Older source omitted") {
		t.Fatal("earliest result was not compacted")
	}
	for _, item := range last[5:7] {
		if item.Role != "tool" || len(item.Content) < 51000 {
			t.Fatal("latest batch lost source")
		}
	}
}

func TestParallelInspectionsApplyEvidenceInCallOrder(t *testing.T) {
	request, _ := reviewInput()
	request.Lines = append(request.Lines, report.ChangedLine{Path: "code.go", Line: 2, Text: "second"})
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Content: []byte("after\nsecond\n")}}})
	var log strings.Builder
	session := tools.NewSession(source, request, &log)
	batch := turn{Calls: []call{
		{"1", "read", `{"side":"head","path":"code.go","start":1,"count":1}`},
		{"2", "diff", `{"path":"","start":1,"count":1}`},
		{"3", "search", `{"side":"head","query":"second","context":1}`},
		{"4", "read", `{"side":"head","path":"code.go","start":2,"count":1}`},
		{"5", "search", searchHead},
		{"6", "read", `{"side":"head","path":"missing","start":1,"count":1}`},
	}}
	results, err := batch.dispatch(t.Context(), session, nil)
	if err != nil || len(results) != 6 || results[1].ID != "2" || !strings.Contains(results[1].Output, "+second") ||
		!strings.HasPrefix(results[5].Output, "error:") || session.Coverage().Repeated != 3 {
		t.Fatal(results, err)
	}
	events := json.NewDecoder(strings.NewReader(log.String()))
	for _, want := range []string{"read", "diff", "search", "read"} {
		var event tools.Event
		if events.Decode(&event) != nil || event.Type != want {
			t.Fatal(log.String())
		}
	}
}

func TestOverlappingReadsKeepThePrefixAndRestoreEvictedLines(t *testing.T) {
	request, _ := reviewInput()
	shared := strings.Repeat("ü", 50)
	source := capture.NewSource(capture.Snapshot{
		BaseFiles: map[string]capture.File{"code.go": {Content: []byte("before\n" + shared + "\n")}},
		Files:     map[string]capture.File{"code.go": {Content: []byte("after\n" + shared + "\nmore\n" + strings.Repeat("x", 65300))}},
	})
	const base = `{"side":"base","path":"code.go","start":1,"count":2}`
	const first = `{"side":"head","path":"code.go","start":1,"count":2}`
	const next = `{"side":"head","path":"code.go","start":2,"count":2}`
	const big = `{"side":"head","path":"code.go","start":4,"count":1}`
	r, bodies := replayInput(t, Config{}, request, source,
		chatTurn(call{"1", "read", base}, call{"2", "read", first}),
		chatTurn(call{"3", "read", next}),
		chatTurn(call{"4", "read", big}),
		chatTurn(call{"5", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 4 {
		t.Fatal(r.Report)
	}
	previous := chatMessages(t, bodies[1])
	middle := chatMessages(t, bodies[2])
	if !strings.Contains(middle[3].Content, shared) || !strings.Contains(middle[4].Content, shared) || previous[4] != middle[4] ||
		strings.Contains(middle[6].Content, shared) || !strings.Contains(middle[6].Content, "Lines 2-2") ||
		!strings.HasSuffix(middle[6].Content, "3\tmore\n[truncated: continue at start=4]") {
		t.Fatal("overlap changed another side, previous output or continuation")
	}
	last := chatMessages(t, bodies[3])
	if !strings.Contains(last[4].Content, "Older source omitted") || !strings.Contains(last[6].Content, shared) {
		t.Fatal("overlap pointed to evicted source")
	}
}

func TestInitialDiffCanSupportAFirstTurnDecision(t *testing.T) {
	r, bodies := replay(t, Config{MaxRequests: 1}, chatTurn(call{"1", "report", reportArgs("after")}, call{"2", "finish", finishOne}))
	if !r.Concluded || len(bodies) != 1 || r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 || r.Stats.ToolCalls != 2 {
		t.Fatal(r.Report)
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

func TestConflictingFinishesLeaveTheReviewOpen(t *testing.T) {
	r, _ := replay(t, Config{MaxRequests: 2},
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "finish", `{"new_findings":0,"outcome":"partial","reason":"need context","title":"Update the example behavior","summary":"Still investigating."}`}, call{"3", "finish", finishDone}))
	if r.Concluded || r.Report.Outcome != report.Partial || r.Report.Summary != "" || strings.Contains(r.Log, `"type":"finish"`) {
		t.Fatalf("conflicting finishes: %+v", r)
	}
}

func TestDeadlineReservesTimeForFinishWithRequestsStillAvailable(t *testing.T) {
	req, source := reviewInput()
	coverage := tools.NewSession(source, req, nil).Coverage()
	notice := budgetNotice(coverage, 20, 80, 15, 15*time.Second, 20*time.Second)
	if !strings.Contains(notice, "finish now") || strings.Contains(notice, "Call diff") || strings.Contains(notice, "reread") {
		t.Fatal(notice)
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
		"truncated": strings.Replace(finish, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1),
		"refused":   strings.Replace(finish, `"delta":{`, `"delta":{"refusal":"no",`, 1),
		"malformed": "data: {\n\n",
		"oversized": ":" + strings.Repeat("x", maxResponseBytes) + "\n\n" + finish,
	} {
		t.Run(name, func(t *testing.T) {
			turns := []string{chatTurn(call{"1", "read", readHead}), chatTurn(call{"2", "report", reportArgs("after")}), end}
			if name == "truncated" {
				turns = append(turns, end) // One retry, which fails the same way.
			}
			r, _ := replay(t, Config{}, turns...)
			if name == "truncated" && (r.Report.Reason != "Provider reached the completion token limit" ||
				!r.Stats.UsageKnown || r.Stats.PromptTokens != 40 || r.Stats.CompletionTokens != 20) {
				t.Fatalf("lost stop reason or usage: %s, %+v", r.Report.Reason, r.Stats)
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
			if r.Report.Outcome != report.Partial || r.Concluded || r.Stats.ToolCalls != 0 || strings.Contains(r.Log, `"type":"read"`) {
				t.Fatalf("review: %+v", r)
			}
		})
	}
}

func TestReviewBudgets(t *testing.T) {
	read := chatTurn(call{"1", "read", readHead})
	r, _ := replay(t, Config{MaxRequests: 1}, read)
	if r.Report.Outcome != report.Partial || r.Concluded || !strings.Contains(r.Report.Reason, "budget") || r.Stats.Requests != 1 {
		t.Fatal(r.Report)
	}
	r, _ = replay(t, Config{MaxToolCalls: 1}, chatTurn(call{"1", "read", readHead}, call{"2", "search", searchHead}))
	if r.Report.Outcome != report.Partial || r.Concluded || r.Stats.ToolCalls != 0 || strings.Contains(r.Log, `"type":"read"`) {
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
	r := client.Run(t.Context(), request, source)
	if r.Report.Outcome != report.Failed || r.Stats.Requests != 0 {
		t.Fatal(r.Report)
	}
}

func TestTruncatedReplyIsRetriedWithAdvice(t *testing.T) {
	cut := strings.Replace(chatTurn(call{"lost", "finish", finishDone}), `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1)
	r, bodies := replay(t, Config{}, cut, chatTurn(call{"1", "finish", finishDone}))
	if !r.Concluded || r.Stats.Retries != 1 || !strings.Contains(string(bodies[1]), "It hit the output limit") || strings.Contains(string(bodies[1]), "lost") {
		t.Fatalf("%+v", r)
	}
}

func TestResumeKeepsAcceptedWorkAndDropsTheInterruptedBatch(t *testing.T) {
	unfinished := strings.Replace(chatTurn(call{"lost", "finish", finishOne}), `"finish_reason":"tool_calls"`, `"finish_reason":null`, 1)
	retry := strings.Replace(chatTurn(call{"more", "read", readHead}), `"prompt_tokens":10`, `"prompt_tokens":10,"prompt_tokens_details":{"cached_tokens":7}`, 1)
	result, bodies := replay(t, Config{MaxRequests: 5},
		chatTurn(call{"read", "read", readHead}), chatTurn(call{"finding", "report", reportArgs("after")}),
		unfinished, retry, chatTurn(call{"end", "finish", finishOne}))
	if !result.Concluded || result.Stats.Requests != 5 || result.Stats.Retries != 1 || result.Stats.ToolCalls != 4 ||
		len(result.Report.Findings) != 1 || result.Stats.UsageKnown {
		t.Fatalf("interrupted review: %+v", result)
	}
	want := engine.TokenUsage{PromptTokens: 10, CachedInputTokens: 7, CompletionTokens: 5, UsageKnown: true}
	if result.Stats.RetryUsage == nil || *result.Stats.RetryUsage != want || result.Stats.PromptTokens != 40 ||
		result.Stats.CachedInputTokens != 7 || result.Stats.CompletionTokens != 20 {
		t.Fatalf("retry usage: %+v, total: %+v", result.Stats.RetryUsage, result.Stats.TokenUsage)
	}
	resumed := string(bodies[3])
	if strings.Count(resumed, "Example defect") != 1 || strings.Contains(resumed, "lost") ||
		!strings.Contains(resumed, "Accepted new findings: 1") || !strings.Contains(resumed, "requests=2") ||
		!strings.Contains(resumed, "Completed tool calls: 2") || strings.Contains(string(bodies[4]), "Interrupted reply") {
		t.Fatal("recovery duplicated work, lost progress or persisted into the next turn")
	}
}

func TestProviderRedirectsAndErrorsStayPrivate(t *testing.T) {
	request, source := reviewInput()
	for _, tc := range []struct {
		status, attempts int
		after, code      string
	}{
		{302, 1, "0", ""},
		{401, 1, "0", ""},
		{429, 1, "0", "insufficient_quota"},
		{429, 1, "3600", "rate_limit_exceeded"},
		{429, 3, "0", "rate_limit_exceeded"},
		{500, 3, "0", ""},
	} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/elsewhere")
			w.Header().Set("Retry-After", tc.after)
			w.WriteHeader(tc.status)
			fmt.Fprintf(w, `{"error":{"code":%q,"message":"private response"}}`, tc.code)
		}))
		client, err := New(Config{Endpoint: server.URL, Model: "test", APIKey: "fake-key"})
		if err != nil {
			t.Fatal(err)
		}
		result := client.Run(t.Context(), request, source)
		server.Close()
		data, _ := json.Marshal(result)
		if int(calls.Load()) != tc.attempts || result.Stats.Requests != tc.attempts || result.Report.Outcome != report.Failed || strings.Contains(string(data)+result.Log, "private response") || strings.Contains(string(data)+result.Log, "fake-key") {
			t.Fatalf("status %d: %+v", tc.status, result)
		}
	}
}

func TestCancellationStopsAnOpenStream(t *testing.T) {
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
			t.Error("review left the stream open")
		}
	}))
	defer server.Close()
	client, err := New(Config{Endpoint: server.URL, Model: "test", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	r := client.Run(ctx, request, source)
	if r.Report.Outcome != report.Cancelled {
		t.Fatal(r.Report)
	}
}

func TestUnreadPagesShareOneTurnAndOnlyCurrentProgressIsReplayed(t *testing.T) {
	req, source := reviewInput()
	req.ChangedFiles = append(req.ChangedFiles, "gone.go", "withheld.txt")
	req.ExcludedFiles = []string{"withheld.txt"}
	req.Lines = append(req.Lines, report.ChangedLine{Path: "gone.go", Line: 1, Removed: true, Text: "old"}, report.ChangedLine{Path: "gone.go", Line: 2, Removed: true, Text: "other"})
	const page = `{"path":"","start":1,"count":1}`
	result, bodies := replayInput(t, Config{}, req, source,
		chatTurn(call{"1", "diff", page}, call{"2", "diff", page}),
		chatTurn(call{"3", "read", readHead}),
		chatTurn(call{"4", "finish", finishDone}))
	if !result.Concluded || result.Report.Outcome != report.Partial || len(result.Report.ReviewedFiles) != 2 {
		t.Fatal(result.Report)
	}
	first := chatMessages(t, bodies[0])[1].Content
	if !strings.Contains(first, "+after") || strings.Contains(first, "withheld.txt") || !strings.Contains(string(bodies[0]), "2 unread changed lines") {
		t.Fatal(first)
	}
	second := chatMessages(t, bodies[1])
	if second[1].Content != first || !strings.Contains(second[3].Content, "-old") || !strings.Contains(second[4].Content, "-other") {
		t.Fatal(second)
	}
	last := string(bodies[2])
	if strings.Count(last, "Remaining budget") != 1 || !strings.Contains(last, "2 of 2 admitted") || strings.Contains(last, "2 unread changed lines") {
		t.Fatal("stale coverage reminder")
	}
}

func TestFinalInspectionWithoutAnotherRequestEarnsNoCoverage(t *testing.T) {
	req, source := reviewInput()
	req.ChangedFiles = append(req.ChangedFiles, "gone.go")
	req.Lines = append(req.Lines, report.ChangedLine{Path: "gone.go", Line: 1, Removed: true, Text: "old"})
	result, _ := replayInput(t, Config{MaxRequests: 2}, req, source,
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "diff", `{"path":"","start":1,"count":200}`}))
	if result.Report.Outcome != report.Partial || len(result.Report.ReviewedFiles) != 1 || result.Report.ReviewedFiles[0] != "code.go" {
		t.Fatal(result.Report)
	}
}

func TestRepeatedInspectionLoopStopsPartial(t *testing.T) {
	result, bodies := replay(t, Config{}, chatTurn(call{"1", "read", readHead}), chatTurn(call{"2", "read", readHead}), chatTurn(call{"3", "read", readHead}))
	if result.Concluded || result.Report.Outcome != report.Partial || len(bodies) != 3 || result.Stats.ToolCalls != 2 || !strings.Contains(result.Report.Reason, "Repeated inspection") {
		t.Fatal(result)
	}
	var closing struct {
		Tools []struct{ Function struct{ Name string } }
	}
	if err := json.Unmarshal(bodies[2], &closing); err != nil {
		t.Fatal(err)
	}
	if len(closing.Tools) != 2 || closing.Tools[0].Function.Name != "report" || closing.Tools[1].Function.Name != "finish" {
		t.Fatalf("unexpected tools after repeated reads: %v", closing.Tools)
	}
}

func TestReadsReuseVisibleDiffAndSearchLinesOnTheSameSide(t *testing.T) {
	req, _ := reviewInput()
	added := strings.Repeat("a", 80)
	match := strings.Repeat("b", 80)
	req.Lines[0].Text = added
	source := capture.NewSource(capture.Snapshot{
		Files: map[string]capture.File{"code.go": {Content: []byte(added + "\n" + match + "\nlast\n")}},
		Diffs: map[string]string{"code.go": "@@ -0,0 +1 @@\n+" + added + "\n"},
	})
	r, bodies := replayInput(t, Config{}, req, source,
		chatTurn(call{"1", "search", `{"side":"head","mode":"literal","query":"last","path_prefix":"","context":1,"offset":0}`}),
		chatTurn(call{"2", "read", readHead}), chatTurn(call{"3", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 3 {
		t.Fatal(r.Report)
	}
	messages := chatMessages(t, bodies[2])
	if !strings.Contains(messages[1].Content, added) || !strings.Contains(messages[3].Content, match) || !strings.Contains(messages[5].Content, "Lines 1-3 shown above") {
		t.Fatal("failed to reuse evidence across inspections")
	}
}

func TestExtraInspectionIsRefusedWithoutLosingTheBatch(t *testing.T) {
	var calls []call
	for _, id := range strings.Fields("a b c d e f g h i") {
		calls = append(calls, call{id, "read", readHead})
	}
	r, bodies := replay(t, Config{}, chatTurn(calls...), chatTurn(call{"j", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 2 || strings.Count(r.Log, `"type":"read"`) != 8 || r.Stats.ToolCalls != 10 {
		t.Fatal(r)
	}
	messages := chatMessages(t, bodies[1])
	if !strings.Contains(messages[11].Content, "Inspection skipped") {
		t.Fatal("missing refusal for ninth call")
	}
}

func TestFreshEvidenceKeepsInspectionsAvailable(t *testing.T) {
	req, _ := reviewInput()
	src := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Content: []byte("after\nnext\n")}}, Diffs: map[string]string{"code.go": "@@ -0,0 +1 @@\n+after\n"}})
	r, bodies := replayInput(t, Config{}, req, src, chatTurn(call{"1", "read", `{"side":"head","path":"code.go","start":1,"count":1}`}), chatTurn(call{"2", "read", readHead}), chatTurn(call{"3", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 3 {
		t.Fatal(r.Report)
	}
	var last struct {
		Tools []struct{ Function struct{ Name string } }
	}
	if err := json.Unmarshal(bodies[2], &last); err != nil {
		t.Fatal(err)
	}
	for _, tool := range last.Tools {
		if tool.Function.Name == "read" {
			return
		}
	}
	t.Fatal("a read with a new line closed the investigation")
}

func TestGuardHintAppearsOnceAndCannotSupportAFinding(t *testing.T) {
	req, _ := reviewInput()
	const write = "m.Full = true"
	req.Lines = []report.ChangedLine{{Path: "code.go", Line: 3, Text: write}}
	source := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{
		"code.go": {Content: []byte("package q\nfunc fill(m *Queue) {\n" + write + "\n}")},
		"use.go":  {Content: []byte("package q\nfunc use(m Queue) {\nif m.Full { stop() }\n}")},
	}})
	claim := strings.Replace(reportArgs(write), `"line":1`, `"line":3`, 1)
	claim = strings.Replace(claim, `"support":null`, `"support":{"path":"use.go","line":3}`, 1)
	r, bodies := replayInput(t, Config{}, req, source,
		chatTurn(call{"1", "diff", `{"path":"","start":1,"count":200}`}),
		chatTurn(call{"2", "report", claim}),
		chatTurn(call{"3", "read", `{"side":"head","path":"use.go","start":3,"count":1}`}),
		chatTurn(call{"4", "report", claim}, call{"5", "finish", finishOne}))
	if !r.Concluded || len(bodies) != 4 || len(r.Report.Findings) != 1 {
		t.Fatal(r.Report)
	}
	for i, b := range bodies {
		if strings.Contains(string(b), "possible guard use.go:3") != (i == 1) {
			t.Fatalf("unexpected hint on turn %d", i+1)
		}
	}
	if !strings.Contains(string(bodies[2]), "Inspect use.go:3 on head") {
		t.Fatal("guard was not checked against actual reads")
	}
}

func TestCompactionPreservesTheLastDiffPage(t *testing.T) {
	req, _ := reviewInput()
	first := strings.Repeat("a", 30000)
	last := strings.Repeat("b", 8000)
	req.Lines = []report.ChangedLine{{Path: "code.go", Line: 1, Text: first}, {Path: "code.go", Line: 2, Text: last}}
	src := capture.NewSource(capture.Snapshot{Files: map[string]capture.File{"code.go": {Content: []byte(first + "\n" + last + "\n")}}, Diffs: map[string]string{"code.go": "@@ -0,0 +1,2 @@\n+" + first + "\n+" + last + "\n"}})
	r, bodies := replayInput(t, Config{}, req, src,
		chatTurn(call{"1", "diff", `{"path":"","start":1,"count":200}`}),
		chatTurn(call{"2", "read", readHead}),
		chatTurn(call{"3", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 3 {
		t.Fatal(r.Report)
	}
	msgs := chatMessages(t, bodies[2])
	if !strings.Contains(msgs[1].Content, first) || !strings.Contains(msgs[3].Content, last) || !strings.Contains(msgs[5].Content, "Lines 1-2 shown above") {
		t.Fatal("overlapping read displaced an earlier diff page")
	}
}
