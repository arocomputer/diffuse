package agents

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine"
)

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

// messagesTurn is a Messages reply that uses tools; input is the arguments JSON.
func messagesTurn(calls ...call) string {
	blocks := []string{`{"type":"text","text":"working"}`}
	for _, c := range calls {
		blocks = append(blocks, `{"type":"tool_use","id":"`+c.id+`","name":"`+c.name+`","input":`+c.arguments+`}`)
	}
	return `{"model":"claude-x","role":"assistant","stop_reason":"tool_use","content":[` + strings.Join(blocks, ",") + `],"usage":{"input_tokens":10,"output_tokens":4,"cache_read_input_tokens":6}}`
}

func TestMessagesProtocolRunsTheToolLoopAndReturnsRefusalsAsErrors(t *testing.T) {
	request, source := reviewInput()
	transport := &capture{t: t, replies: []string{
		messagesTurn(call{"toolu_1", "read", readHead}),
		messagesTurn(call{"toolu_2", "report", reportArgs("invented")}),
		messagesTurn(call{"toolu_3", "report", reportArgs("after")}, call{"toolu_4", "finish", finishDone}),
	}}
	client, err := NewDiffuse(DiffuseConfig{Protocol: Messages, Endpoint: "https://api.example/v1/messages", Model: "claude-x", APIKey: "secret-key", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	result := client.Run(context.Background(), request, source, nil)
	if err := engine.ValidateReport(request, result.Report); err != nil {
		t.Fatal(err)
	}
	if result.Report.Outcome != engine.Completed || len(result.Report.Findings) != 1 || result.Report.Findings[0].Evidence != "after" || result.Stats.Requests != 3 || result.Stats.ToolCalls != 4 || result.Stats.PromptTokens != 48 || result.Stats.CompletionTokens != 12 || !result.Stats.UsageKnown || result.Profile.Adapter != "messages-v1" {
		t.Fatalf("result = %+v", result)
	}
	if transport.headers[0].Get("x-api-key") != "secret-key" || transport.headers[0].Get("anthropic-version") != anthropicVersion || transport.headers[0].Get("Authorization") != "" {
		t.Fatalf("headers = %v", transport.headers[0])
	}
	first := transport.bodies[0]
	if !strings.Contains(string(first["system"]), "You review a set of changes") || string(first["max_tokens"]) != "4096" || strings.Count(string(first["tools"]), `"input_schema"`) != 4 || strings.Contains(string(first["tools"]), `"function"`) {
		t.Fatalf("first request = %v", first)
	}
	var messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(transport.bodies[2]["messages"], &messages); err != nil || len(messages) != 5 || messages[1].Role != "assistant" || messages[2].Role != "user" {
		t.Fatalf("messages = %s", transport.bodies[2]["messages"])
	}
	if !strings.Contains(string(messages[1].Content), `"tool_use"`) || !strings.Contains(string(messages[2].Content), `"tool_use_id":"toolu_1"`) || !strings.Contains(string(messages[2].Content), `1\tafter`) || strings.Contains(string(messages[2].Content), "is_error") {
		t.Fatalf("tool turn not replayed with its result: %s / %s", messages[1].Content, messages[2].Content)
	}
	if !strings.Contains(string(messages[4].Content), `"is_error":true`) || !strings.Contains(string(messages[4].Content), "line 1 is: after") {
		t.Fatalf("refusal was not an error result: %s", messages[4].Content)
	}
}

func TestMessagesFailsClosedOnRefusalTruncationAndBadState(t *testing.T) {
	request, source := reviewInput()
	for name, body := range map[string]string{
		"refusal":        `{"role":"assistant","stop_reason":"refusal","content":[{"type":"text","text":"no"}]}`,
		"max_tokens":     `{"role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"{}"}]}`,
		"pause":          `{"role":"assistant","stop_reason":"pause_turn","content":[{"type":"text","text":"x"}]}`,
		"tool_use empty": `{"role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"x"}]}`,
		"no content":     `{"role":"assistant","stop_reason":"end_turn","content":[]}`,
		"not assistant":  `{"role":"user","stop_reason":"end_turn","content":[{"type":"text","text":"{}"}]}`,
		"prose only":     `{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"not a review"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			client, err := NewDiffuse(DiffuseConfig{Protocol: Messages, Endpoint: "https://api.example/x", Model: "m", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(body), nil })})
			if err != nil {
				t.Fatal(err)
			}
			result := client.Run(context.Background(), request, source, nil)
			if result.Report.Outcome != engine.Failed || len(result.Report.Findings) != 0 || engine.ValidateReport(request, result.Report) != nil {
				t.Fatalf("result = %+v", result.Report)
			}
		})
	}
}

func TestMessagesProseGetsTheReminderWithTheReplyReplayed(t *testing.T) {
	request, source := reviewInput()
	transport := &capture{t: t, replies: []string{
		messagesTurn(call{"toolu_1", "read", readHead}),
		`{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"All good."}]}`,
		messagesTurn(call{"toolu_2", "finish", finishDone}),
	}}
	client, err := NewDiffuse(DiffuseConfig{Protocol: Messages, Endpoint: "https://api.example/x", Model: "m", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	if result := client.Run(context.Background(), request, source, nil); result.Report.Outcome != engine.Completed || result.Stats.Requests != 3 {
		t.Fatalf("result = %+v", result.Report)
	}
	messages := string(transport.bodies[2]["messages"])
	if !strings.Contains(messages, `"All good."`) || !strings.Contains(messages, reminder) {
		t.Fatalf("reminder turn = %s", messages)
	}
}

func TestUnknownProtocolIsRejectedAndDigestsDifferByProtocol(t *testing.T) {
	if _, err := NewDiffuse(DiffuseConfig{Protocol: "grpc", Endpoint: "https://api.example/x", Model: "m"}); err == nil {
		t.Fatal("unknown protocol accepted")
	}
	digests := map[string]bool{}
	for _, protocol := range []string{"", Messages} {
		client, err := NewDiffuse(DiffuseConfig{Protocol: protocol, Endpoint: "https://api.example/x", Model: "m"})
		if err != nil {
			t.Fatal(err)
		}
		digests[client.Profile().Digest] = true
	}
	if len(digests) != 2 {
		t.Fatal("profiles of different protocols must have different identities")
	}
}
