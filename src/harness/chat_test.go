package harness

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

// roundTripFunc exercises the real HTTP protocol without opening network sockets.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// reviewInput supplies a frozen disclosed change, not evaluator labels or a model call.
func reviewInput() (core.ReviewRequest, *workspace.Source) {
	r := core.ReviewRequest{Identity: core.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}, ChangedFiles: []string{"code.go"}, Lines: []core.ChangedLine{{Path: "code.go", Line: 1, Text: "after"}}}
	s := workspace.NewSource(workspace.Snapshot{Files: map[string]workspace.File{"code.go": {Mode: "100644", Content: []byte("after\n")}}, BaseFiles: map[string]workspace.File{"code.go": {Mode: "100644", Content: []byte("before\n")}}})
	return r, s
}

// response wraps fake provider JSON in the same bounded-body path as real requests.
func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

// finalResponse generates a protocol envelope, keeping report assertions separate.
func finalResponse(report core.ReviewReport) string {
	content, _ := json.Marshal(report)
	data, _ := json.Marshal(map[string]any{"model": "reported-model", "choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": string(content)}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5}})
	return string(data)
}

func TestInvestigationUsesOnlyCapturedToolsAndBindsReport(t *testing.T) {
	request, source := reviewInput()
	calls := 0
	config := Config{Endpoint: "https://model.example/v1/chat/completions", Model: "chosen-model", APIKey: "test-provider-key", Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://model.example/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-provider-key" {
			t.Fatal("wrong provider target/auth")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "test-provider-key") {
			t.Fatal("credential entered model prompt")
		}
		var payload chatRequest
		if err := json.Unmarshal(data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Model != "chosen-model" || payload.Store || payload.MaxCompletionTokens != 4096 {
			t.Fatal("incorrect execution profile")
		}
		if calls == 1 {
			return response(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,"tool_calls":[{"id":"read-1","type":"function","function":{"name":"read","arguments":"{\"side\":\"head\",\"path\":\"code.go\",\"start\":1,\"count\":20}"}},{"id":"escape-1","type":"function","function":{"name":"read","arguments":"{\"side\":\"head\",\"path\":\"/etc/passwd\",\"start\":1,\"count\":20}"}}]}}]}`), nil
		}
		if calls != 2 || len(payload.Messages) != 5 || !strings.Contains(payload.Messages[3].Content, `"text":"after"`) || !strings.Contains(payload.Messages[4].Content, "not admitted") {
			t.Fatal("tool conversation missing bounded captured result", string(data))
		}
		return response(finalResponse(core.ReviewReport{Identity: request.Identity, Outcome: core.Completed, ReviewedFiles: []string{"code.go"}, Findings: []core.Finding{{Path: "code.go", Line: 1, Title: "Example defect", Body: "Example failure conditions", Evidence: "after"}}})), nil
	})}
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != core.Completed || result.Stats.Requests != 2 || result.Stats.ToolCalls != 2 || len(result.Report.Findings) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Stats.UsageKnown || result.Stats.PromptTokens != 10 || result.Stats.ReportedModel != "reported-model" {
		t.Fatal("missing usage was represented as known")
	}
}

func TestInvalidOrTruncatedProviderResultsNeverBecomeCleanReviews(t *testing.T) {
	request, source := reviewInput()
	wrong := core.ReviewReport{Identity: request.Identity, Outcome: core.Completed, ReviewedFiles: []string{"code.go"}}
	wrong.Identity.HeadSHA = strings.Repeat("f", 40)
	for name, body := range map[string]string{
		"wrong identity": finalResponse(wrong),
		"truncated":      `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"{}"}}]}`,
		"refused":        `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","refusal":"no","content":"{}"}}]}`,
		"duplicate JSON": `{"choices":[],"choices":[]}`,
		"oversized":      strings.Repeat("x", maxResponseBytes+1),
		"malformed":      `{"choices":`,
		"empty choices":  `{"choices":[]}`,
		"bad evidence":   finalResponse(core.ReviewReport{Identity: request.Identity, Outcome: core.Completed, ReviewedFiles: []string{"code.go"}, Findings: []core.Finding{{Path: "code.go", Line: 1, Evidence: "invented", Title: "Defect", Body: "Impact"}}}),
	} {
		t.Run(name, func(t *testing.T) {
			client, err := New(Config{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(body), nil })})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			result := client.Run(context.Background(), request, source, nil)
			if result.Report.Outcome != core.Failed || result.Report.Reason == "" || len(result.Report.Findings) != 0 {
				t.Fatal("invalid result became publishable", result)
			}
			if err := core.ValidateReport(request, result.Report); err != nil {
				t.Fatal("failure report is invalid", err)
			}
		})
	}
}

func TestRequestBudgetAndCancellationStopInvestigation(t *testing.T) {
	request, source := reviewInput()
	client, err := New(Config{Endpoint: "https://model.example/chat", Model: "model", MaxRequests: 1, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"one","type":"function","function":{"name":"search","arguments":"{\"side\":\"head\",\"query\":\"after\",\"path_prefix\":\"\"}"}}]}}]}`), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != core.Failed || result.Stats.Requests != 1 || !strings.Contains(result.Report.Reason, "budget") {
		t.Fatal("request limit ignored", result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result = client.Run(ctx, request, source, nil)
	if result.Report.Outcome != core.Cancelled || result.Stats.Requests != 0 {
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
	if result.Report.Outcome != core.Cancelled || len(result.Report.Findings) != 0 {
		t.Fatal("in-flight cancellation lost", result)
	}
}

func TestToolBudgetAndDuplicateCallIDsFailClosed(t *testing.T) {
	request, source := reviewInput()
	call := `{"id":"same-id","type":"function","function":{"name":"search","arguments":"{\"side\":\"head\",\"query\":\"after\",\"path_prefix\":\"\"}"}}`
	for _, test := range []struct {
		name         string
		budget       int
		calls        string
		wantRequests int
	}{
		{"budget", 1, call + "," + strings.ReplaceAll(call, "same-id", "other-id"), 1},
		{"duplicate ID in one response", 64, call + "," + call, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, err := New(Config{Endpoint: "https://model.example/chat", Model: "model", MaxToolCalls: test.budget, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return response(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[` + test.calls + `]}}]}`), nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			result := client.Run(context.Background(), request, source, nil)
			if result.Report.Outcome != core.Failed || result.Stats.Requests != test.wantRequests || len(result.Report.Findings) != 0 {
				t.Fatal("unsafe tool execution continued", result)
			}
		})
	}
}

// Compatible servers number calls per response and may report "stop" with tool calls.
func TestPerResponseCallIDsAndStopWithToolCallsContinueInvestigation(t *testing.T) {
	request, source := reviewInput()
	call := `{"id":"call_0","type":"function","function":{"name":"search","arguments":"{\"side\":\"head\",\"query\":\"after\",\"path_prefix\":\"\"}"}}`
	turns := 0
	client, err := New(Config{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		turns++
		if turns <= 2 {
			return response(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","tool_calls":[` + call + `]}}]}`), nil
		}
		return response(finalResponse(core.ReviewReport{Identity: request.Identity, Outcome: core.Completed, ReviewedFiles: []string{"code.go"}})), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if result := client.Run(context.Background(), request, source, nil); result.Report.Outcome != core.Completed || result.Stats.ToolCalls != 2 {
		t.Fatal("compatible tool turns were rejected", result.Report)
	}
}

func TestOversizedInputFailsBeforeDisclosure(t *testing.T) {
	request, source := reviewInput()
	request.Lines[0].Text = strings.Repeat("x", maxRequestBytes+1)
	client, err := New(Config{Endpoint: "https://model.example/chat", Model: "model", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("over-limit source disclosed"); return nil, nil })})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != core.Failed || result.Stats.Requests != 0 {
		t.Fatal("input budget was not enforced", result)
	}
}

func TestProviderRedirectsAndErrorsDoNotLeakCredentialsOrBodies(t *testing.T) {
	request, source := reviewInput()
	for _, status := range []int{302, 401, 429, 500} {
		calls := 0
		client, err := New(Config{Endpoint: "https://model.example/chat", Model: "model", APIKey: "fake-key", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.example/chat"}}, Body: io.NopCloser(strings.NewReader("echoed-secret-body"))}, nil
		})})
		if err != nil {
			t.Fatal(err)
		}
		result := client.Run(context.Background(), request, source, nil)
		client.Close()
		data, _ := json.Marshal(result)
		if calls != 1 || result.Report.Outcome != core.Failed || result.Stats.UsageKnown || strings.Contains(string(data), "echoed-secret-body") || strings.Contains(string(data), "fake-key") {
			t.Fatal("redirect, retry or error disclosure", result)
		}
	}
}

func TestProfileIsExplicitBoundedAndCredentialIndependent(t *testing.T) {
	for _, endpoint := range []string{"http://remote.example/chat", "http://localhost/chat", "https://user:secret@model.example/chat", "https://model.example/chat?key=secret", "https://model.example/chat#fragment", "/chat"} {
		if _, err := New(Config{Endpoint: endpoint, Model: "model"}); err == nil {
			t.Fatal("accepted unsafe endpoint", endpoint)
		}
	}
	for _, config := range []Config{{MaxRequests: -1}, {MaxToolCalls: 513}, {Timeout: time.Nanosecond}, {MaxCompletionTokens: 16385}} {
		config.Endpoint, config.Model = "https://model.example/chat", "model"
		if _, err := New(config); err == nil {
			t.Fatal("accepted invalid limits")
		}
	}
	a, err := New(Config{Endpoint: "http://127.0.0.1:8000/v1/chat/completions", Model: "local"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := New(Config{Endpoint: a.config.Endpoint, Model: "local", APIKey: "other-key"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	c, err := New(Config{Endpoint: a.config.Endpoint, Model: "local", MaxRequests: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if a.profile.Digest != b.profile.Digest || a.profile.Digest == c.profile.Digest {
		t.Fatal("profile identity does not distinguish scope from credentials")
	}
}
