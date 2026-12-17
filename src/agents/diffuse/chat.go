package diffuse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/arocomputer/diffuse/src/agents/share/tools"
)

type message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Refusal    string     `json:"refusal,omitempty"`
}
type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}
type chatRequest struct {
	Model               string          `json:"model"`
	Messages            []message       `json:"messages"`
	Tools               json.RawMessage `json:"tools"`
	MaxCompletionTokens int             `json:"max_completion_tokens"`
	Store               bool            `json:"store"`
}
type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message      message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     *int64 `json:"prompt_tokens"`
		CompletionTokens *int64 `json:"completion_tokens"`
	} `json:"usage"`
}

// chatProtocol is OpenAI-style Chat Completions with strict function tools.
type chatProtocol struct {
	messages []message
	tools    json.RawMessage
	pending  message
}

func (p *chatProtocol) begin(system, user string, definitions []tools.Definition) {
	p.messages = []message{{Role: "system", Content: system}, {Role: "user", Content: user}}
	list := make([]map[string]any, len(definitions))
	for i, d := range definitions {
		list[i] = map[string]any{"type": "function", "function": map[string]any{"name": d.Name, "description": d.Description, "parameters": d.Schema, "strict": true}}
	}
	p.tools, _ = json.Marshal(list)
}

func (p *chatProtocol) build(ctx context.Context, config Config) (*http.Request, error) {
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
	if choice.FinishReason != "stop" && choice.FinishReason != "tool_calls" {
		return turn{}, errors.New("Provider stopped before completing a reply")
	}
	if choice.FinishReason == "tool_calls" && len(answer.ToolCalls) == 0 {
		return turn{}, errors.New("Agent exceeded tool call budget or returned invalid tool state")
	}
	p.pending = message{Role: "assistant", Content: answer.Content, ToolCalls: answer.ToolCalls}
	// Some compatible servers report "stop" alongside tool calls.
	for _, c := range answer.ToolCalls {
		if c.Type != "function" {
			return turn{}, errors.New("Agent returned invalid or duplicate tool call identity")
		}
		t.calls = append(t.calls, call{id: c.ID, name: c.Function.Name, arguments: c.Function.Arguments})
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
