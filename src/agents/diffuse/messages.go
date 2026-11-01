package diffuse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/arocomputer/diffuse/src/agents/share/tools"
)

// anthropicVersion is the stable Messages API version header value.
const anthropicVersion = "2023-06-01"

// messagesProtocol is the Anthropic Messages API with client-side tools. The
// assistant's content blocks are replayed exactly as received, so any extended
// thinking blocks stay intact between tool turns.
type messagesProtocol struct {
	system   string
	tools    []map[string]any
	messages []json.RawMessage
	pending  json.RawMessage
}

func (p *messagesProtocol) begin(system, user string, definitions []tools.Definition) {
	p.system = system
	p.tools = make([]map[string]any, len(definitions))
	for i, d := range definitions {
		p.tools[i] = map[string]any{"name": d.Name, "description": d.Description, "input_schema": d.Schema}
	}
	first, _ := json.Marshal(map[string]any{"role": "user", "content": user})
	p.messages = []json.RawMessage{first}
}

func (p *messagesProtocol) build(ctx context.Context, config Config) (*http.Request, error) {
	payload, err := json.Marshal(map[string]any{"model": config.Model, "max_tokens": config.MaxCompletionTokens, "system": p.system, "messages": p.messages, "tools": p.tools, "tool_choice": map[string]any{"type": "auto"}})
	if err != nil || len(payload) > maxRequestBytes {
		return nil, errors.New("Conversation exceeds request byte budget")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, config.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("Cannot construct provider request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("anthropic-version", anthropicVersion)
	if config.APIKey != "" {
		request.Header.Set("x-api-key", config.APIKey)
	}
	return request, nil
}

type messagesResponse struct {
	Model      string            `json:"model"`
	Role       string            `json:"role"`
	StopReason string            `json:"stop_reason"`
	Content    []json.RawMessage `json:"content"`
	Usage      *struct {
		InputTokens         *int64 `json:"input_tokens"`
		OutputTokens        *int64 `json:"output_tokens"`
		CacheCreationTokens int64  `json:"cache_creation_input_tokens"`
		CacheReadTokens     int64  `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

func (p *messagesProtocol) parse(data []byte) (turn, error) {
	var reply messagesResponse
	if err := json.Unmarshal(data, &reply); err != nil || reply.Role != "assistant" || len(reply.Content) == 0 {
		return turn{}, errors.New("Provider returned an invalid completion")
	}
	t := turn{model: reply.Model}
	if u := reply.Usage; u != nil && u.InputTokens != nil && u.OutputTokens != nil {
		// Cached prompt tokens are reported separately from input_tokens.
		prompt := *u.InputTokens + u.CacheCreationTokens + u.CacheReadTokens
		t.usage = &usage{&prompt, u.OutputTokens}
	}
	var text bytes.Buffer
	for _, raw := range reply.Content {
		var block struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if json.Unmarshal(raw, &block) != nil {
			return turn{}, errors.New("Provider returned an invalid completion")
		}
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			if len(block.Input) == 0 {
				block.Input = json.RawMessage("{}")
			}
			t.calls = append(t.calls, call{id: block.ID, name: block.Name, arguments: string(block.Input)})
		}
	}
	content, _ := json.Marshal(reply.Content)
	p.pending, _ = json.Marshal(map[string]json.RawMessage{"role": json.RawMessage(`"assistant"`), "content": content})
	switch reply.StopReason {
	case "end_turn":
		if len(t.calls) != 0 {
			return turn{}, errors.New("Agent exceeded tool call budget or returned invalid tool state")
		}
		t.kind, t.text = turnFinal, text.String()
	case "tool_use":
		if len(t.calls) == 0 {
			return turn{}, errors.New("Agent exceeded tool call budget or returned invalid tool state")
		}
		t.kind = turnTools
	case "refusal":
		return turn{}, errors.New("Provider refused or returned an invalid assistant message")
	default: // max_tokens, pause_turn, stop_sequence and anything new
		return turn{}, errors.New("Provider stopped before completing a reply")
	}
	return t, nil
}

func (p *messagesProtocol) results(results []toolResult) {
	blocks := make([]map[string]any, len(results))
	for i, r := range results {
		blocks[i] = map[string]any{"type": "tool_result", "tool_use_id": r.id, "content": r.output}
		if r.isError {
			blocks[i]["is_error"] = true
		}
	}
	user, _ := json.Marshal(map[string]any{"role": "user", "content": blocks})
	p.messages = append(p.messages, p.pending, user)
}

func (p *messagesProtocol) remind(text string) {
	user, _ := json.Marshal(map[string]any{"role": "user", "content": text})
	p.messages = append(p.messages, p.pending, user)
}
