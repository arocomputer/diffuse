package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// responsesProtocol is the OpenAI Responses API used statelessly: store is false, so
// every turn replays the conversation, including reasoning items, which are requested
// with their encrypted content so they can be passed back between tool turns.
type responsesProtocol struct {
	system  string
	input   []json.RawMessage
	pending []json.RawMessage
}

func (p *responsesProtocol) begin(system, user string) {
	p.system = system
	first, _ := json.Marshal(map[string]any{"role": "user", "content": user})
	p.input = []json.RawMessage{first}
}

func (p *responsesProtocol) build(ctx context.Context, config Config) (*http.Request, error) {
	tools := make([]map[string]any, len(toolDefinitions))
	for i, d := range toolDefinitions {
		tools[i] = map[string]any{"type": "function", "name": d.Name, "description": d.Description, "parameters": d.Parameters, "strict": true}
	}
	payload, err := json.Marshal(map[string]any{
		"model": config.Model, "instructions": p.system, "input": p.input, "tools": tools,
		"store": false, "max_output_tokens": config.MaxCompletionTokens,
		"text":    map[string]any{"format": map[string]string{"type": "json_object"}},
		"include": []string{"reasoning.encrypted_content"},
	})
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

type responsesResponse struct {
	Model             string            `json:"model"`
	Status            string            `json:"status"`
	IncompleteDetails *struct{}         `json:"incomplete_details"`
	Output            []json.RawMessage `json:"output"`
	Usage             *struct {
		InputTokens  *int64 `json:"input_tokens"`
		OutputTokens *int64 `json:"output_tokens"`
	} `json:"usage"`
}

func (p *responsesProtocol) parse(data []byte) (turn, error) {
	var reply responsesResponse
	if err := json.Unmarshal(data, &reply); err != nil || len(reply.Output) == 0 {
		return turn{}, errors.New("Provider returned an invalid completion")
	}
	if reply.Status != "completed" {
		return turn{}, errors.New("Provider stopped before completing a report")
	}
	t := turn{model: reply.Model}
	if u := reply.Usage; u != nil && u.InputTokens != nil && u.OutputTokens != nil {
		t.usage = &usage{u.InputTokens, u.OutputTokens}
	}
	var text bytes.Buffer
	for _, raw := range reply.Output {
		var item struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &item) != nil {
			return turn{}, errors.New("Provider returned an invalid completion")
		}
		switch item.Type {
		case "function_call":
			t.calls = append(t.calls, call{id: item.CallID, name: item.Name, arguments: item.Arguments})
		case "message":
			for _, part := range item.Content {
				if part.Type == "refusal" || part.Refusal != "" {
					return turn{}, errors.New("Provider refused or returned an invalid assistant message")
				}
				if part.Type == "output_text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	if len(t.calls) > 0 {
		t.kind = turnTools
		p.pending = reply.Output
		return t, nil
	}
	t.kind, t.text = turnFinal, text.String()
	return t, nil
}

func (p *responsesProtocol) results(results []toolResult) {
	p.input = append(p.input, p.pending...)
	for _, r := range results {
		item, _ := json.Marshal(map[string]string{"type": "function_call_output", "call_id": r.id, "output": r.output})
		p.input = append(p.input, item)
	}
}
