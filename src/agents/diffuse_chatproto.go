package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// chatProtocol is OpenAI-style Chat Completions with strict function tools.
type chatProtocol struct {
	messages []message
	tools    json.RawMessage
	pending  message
}

func (p *chatProtocol) begin(system, user string, definitions []Definition) {
	p.messages = []message{{Role: "system", Content: system}, {Role: "user", Content: user}}
	list := make([]map[string]any, len(definitions))
	for i, d := range definitions {
		list[i] = map[string]any{"type": "function", "function": map[string]any{"name": d.Name, "description": d.Description, "parameters": d.Schema, "strict": true}}
	}
	p.tools, _ = json.Marshal(list)
}

func (p *chatProtocol) build(ctx context.Context, config DiffuseConfig) (*http.Request, error) {
	payload, err := json.Marshal(chatRequest{Model: config.Model, Messages: p.messages, Tools: p.tools, MaxCompletionTokens: config.MaxCompletionTokens})
	if err != nil || len(payload) > maxRequestBytes {
		return nil, errors.New("Conversation exceeds request byte budget")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, config.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("Cannot construct provider request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if config.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+config.APIKey)
	}
	return request, nil
}

func (p *chatProtocol) parse(data []byte) (turn, error) {
	var completion chatResponse
	if err := json.Unmarshal(data, &completion); err != nil || len(completion.Choices) != 1 {
		return turn{}, errors.New("Provider returned an invalid completion")
	}
	t := turn{model: completion.Model}
	if u := completion.Usage; u != nil && u.PromptTokens != nil && u.CompletionTokens != nil {
		t.usage = &usage{u.PromptTokens, u.CompletionTokens}
	}
	choice := completion.Choices[0]
	answer := choice.Message
	if answer.Role != "assistant" || answer.Refusal != "" {
		return turn{}, errors.New("Provider refused or returned an invalid assistant message")
	}
	// Some compatible servers report "stop" alongside tool calls; the calls decide.
	finish := choice.FinishReason
	if finish == "stop" && len(answer.ToolCalls) != 0 {
		finish = "tool_calls"
	}
	p.pending = message{Role: "assistant", Content: answer.Content, ToolCalls: answer.ToolCalls}
	switch finish {
	case "stop":
		t.kind, t.text = turnFinal, answer.Content
	case "tool_calls":
		t.kind = turnTools
		for _, c := range answer.ToolCalls {
			if c.Type != "function" {
				return turn{}, errors.New("Agent returned invalid or duplicate tool call identity")
			}
			t.calls = append(t.calls, call{id: c.ID, name: c.Function.Name, arguments: c.Function.Arguments})
		}
	default:
		return turn{}, errors.New("Provider stopped before completing a reply")
	}
	return t, nil
}

func (p *chatProtocol) results(results []toolResult) {
	p.messages = append(p.messages, p.pending)
	for _, r := range results {
		output := r.output
		if r.isError {
			output = "error: " + output
		}
		p.messages = append(p.messages, message{Role: "tool", ToolCallID: r.id, Content: output})
	}
}

func (p *chatProtocol) remind(text string) {
	p.messages = append(p.messages, p.pending, message{Role: "user", Content: text})
}
