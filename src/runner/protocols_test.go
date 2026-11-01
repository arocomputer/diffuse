package runner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
)

func reportJSON(request core.ReviewRequest) string {
	data, _ := json.Marshal(core.ReviewReport{Identity: request.Identity, Outcome: core.Completed, ReviewedFiles: []string{"code.go"}, Findings: []core.Finding{{Path: "code.go", Line: 1, Title: "Defect", Body: "Impact", Evidence: "after"}}})
	return string(data)
}

// capture records each request body and plays back scripted replies.
type capture struct {
	t       *testing.T
	replies []string
	bodies  []map[string]json.RawMessage
	headers []http.Header
}

func (c *capture) RoundTrip(r *http.Request) (*http.Response, error) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]json.RawMessage
	if err := json.Unmarshal(data, &body); err != nil {
		c.t.Fatal("request is not JSON", err)
	}
	c.bodies = append(c.bodies, body)
	c.headers = append(c.headers, r.Header.Clone())
	reply := c.replies[0]
	c.replies = c.replies[1:]
	return response(reply), nil
}

func TestMessagesProtocolRunsAToolLoopAndBindsTheReport(t *testing.T) {
	request, source := reviewInput()
	text, _ := json.Marshal(reportJSON(request))
	transport := &capture{t: t, replies: []string{
		`{"model":"claude-x","role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"reading"},{"type":"tool_use","id":"toolu_1","name":"read","input":{"side":"head","path":"code.go","start":1,"count":5}}],"usage":{"input_tokens":10,"output_tokens":4,"cache_read_input_tokens":6}}`,
		`{"model":"claude-x","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":` + string(text) + `}],"usage":{"input_tokens":20,"output_tokens":9}}`,
	}}
	client, err := New(Config{Protocol: Messages, Endpoint: "https://api.example/v1/messages", Model: "claude-x", APIKey: "secret-key", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != core.Completed || len(result.Report.Findings) != 1 || result.Stats.Requests != 2 || result.Stats.ToolCalls != 1 || result.Stats.PromptTokens != 36 || result.Stats.CompletionTokens != 13 || !result.Stats.UsageKnown || result.Profile.Adapter != "messages-v1" {
		t.Fatalf("result = %+v", result)
	}
	if transport.headers[0].Get("x-api-key") != "secret-key" || transport.headers[0].Get("anthropic-version") != anthropicVersion || transport.headers[0].Get("Authorization") != "" {
		t.Fatalf("headers = %v", transport.headers[0])
	}
	first, second := transport.bodies[0], transport.bodies[1]
	if !strings.Contains(string(first["system"]), "You are Diffuse") || string(first["max_tokens"]) != "4096" || !strings.Contains(string(first["tools"]), `"input_schema"`) || strings.Contains(string(first["tools"]), `"function"`) {
		t.Fatalf("first request = %v", first)
	}
	var messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(second["messages"], &messages); err != nil || len(messages) != 3 || messages[1].Role != "assistant" || messages[2].Role != "user" {
		t.Fatalf("messages = %s", second["messages"])
	}
	if !strings.Contains(string(messages[1].Content), `"tool_use"`) || !strings.Contains(string(messages[2].Content), `"tool_use_id":"toolu_1"`) || !strings.Contains(string(messages[2].Content), "after") {
		t.Fatalf("tool turn not replayed with its result: %s / %s", messages[1].Content, messages[2].Content)
	}
}

func TestResponsesProtocolReplaysReasoningItemsStatelessly(t *testing.T) {
	request, source := reviewInput()
	text, _ := json.Marshal(reportJSON(request))
	transport := &capture{t: t, replies: []string{
		`{"model":"gpt-x","status":"completed","output":[{"type":"reasoning","id":"rs_1","encrypted_content":"opaque","summary":[]},{"type":"function_call","call_id":"call_1","name":"search","arguments":"{\"side\":\"head\",\"query\":\"after\",\"path_prefix\":\"\"}"}],"usage":{"input_tokens":11,"output_tokens":3}}`,
		`{"model":"gpt-x","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":` + string(text) + `}]}],"usage":{"input_tokens":30,"output_tokens":8}}`,
	}}
	client, err := New(Config{Protocol: Responses, Endpoint: "https://api.example/v1/responses", Model: "gpt-x", APIKey: "secret-key", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != core.Completed || len(result.Report.Findings) != 1 || result.Stats.ToolCalls != 1 || result.Stats.PromptTokens != 41 || result.Profile.Adapter != "responses-v1" {
		t.Fatalf("result = %+v", result)
	}
	if transport.headers[0].Get("Authorization") != "Bearer secret-key" {
		t.Fatalf("headers = %v", transport.headers[0])
	}
	first, second := transport.bodies[0], transport.bodies[1]
	if string(first["store"]) != "false" || !strings.Contains(string(first["include"]), "reasoning.encrypted_content") || !strings.Contains(string(first["text"]), "json_object") || !strings.Contains(string(first["tools"]), `"strict":true`) || strings.Contains(string(first["tools"]), `"function":`) {
		t.Fatalf("first request = %v", first)
	}
	replay := string(second["input"])
	for _, want := range []string{`"encrypted_content":"opaque"`, `"call_id":"call_1"`, `"type":"function_call_output"`} {
		if !strings.Contains(replay, want) {
			t.Fatalf("second request input lacks %s: %s", want, replay)
		}
	}
}

func TestNewProtocolsFailClosedOnRefusalTruncationAndBadState(t *testing.T) {
	request, source := reviewInput()
	for name, test := range map[string]struct{ protocol, body string }{
		"messages refusal":        {Messages, `{"role":"assistant","stop_reason":"refusal","content":[{"type":"text","text":"no"}]}`},
		"messages max_tokens":     {Messages, `{"role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"{}"}]}`},
		"messages pause":          {Messages, `{"role":"assistant","stop_reason":"pause_turn","content":[{"type":"text","text":"x"}]}`},
		"messages tool_use empty": {Messages, `{"role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"x"}]}`},
		"messages no content":     {Messages, `{"role":"assistant","stop_reason":"end_turn","content":[]}`},
		"messages not assistant":  {Messages, `{"role":"user","stop_reason":"end_turn","content":[{"type":"text","text":"{}"}]}`},
		"responses incomplete":    {Responses, `{"status":"incomplete","output":[{"type":"message","content":[{"type":"output_text","text":"{}"}]}]}`},
		"responses refusal":       {Responses, `{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"no"}]}]}`},
		"responses empty":         {Responses, `{"status":"completed","output":[]}`},
		"responses failed":        {Responses, `{"status":"failed","output":[{"type":"message","content":[]}]}`},
		"messages fenced junk":    {Messages, `{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"not a report"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			client, err := New(Config{Protocol: test.protocol, Endpoint: "https://api.example/x", Model: "m", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(test.body), nil })})
			if err != nil {
				t.Fatal(err)
			}
			result := client.Run(context.Background(), request, source, nil)
			if result.Report.Outcome != core.Failed || len(result.Report.Findings) != 0 || core.ValidateReport(request, result.Report) != nil {
				t.Fatalf("result = %+v", result.Report)
			}
		})
	}
}

func TestMessagesFinalAnswerMayBeFencedButStillMustValidate(t *testing.T) {
	request, source := reviewInput()
	fenced, _ := json.Marshal("Here:\n```json\n" + reportJSON(request) + "\n```")
	client, err := New(Config{Protocol: Messages, Endpoint: "https://api.example/x", Model: "m", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(`{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":` + string(fenced) + `}]}`), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	if result := client.Run(context.Background(), request, source, nil); result.Report.Outcome != core.Completed {
		t.Fatalf("report = %+v", result.Report)
	}
}

func TestUnknownProtocolIsRejectedAndDigestsDifferByProtocol(t *testing.T) {
	if _, err := New(Config{Protocol: "grpc", Endpoint: "https://api.example/x", Model: "m"}); err == nil {
		t.Fatal("unknown protocol accepted")
	}
	digests := map[string]bool{}
	for _, protocol := range []string{"", Messages, Responses} {
		client, err := New(Config{Protocol: protocol, Endpoint: "https://api.example/x", Model: "m"})
		if err != nil {
			t.Fatal(err)
		}
		digests[client.Profile().Digest] = true
	}
	if len(digests) != 3 {
		t.Fatal("profiles of different protocols must have different identities")
	}
}
