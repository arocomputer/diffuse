package runner

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Protocol names. Each selects one provider wire format for the same bounded loop.
const (
	// Chat is the OpenAI-style Chat Completions protocol, also spoken by most local servers.
	Chat = "chat"
	// Messages is the Anthropic Messages API.
	Messages = "messages"
	// Responses is the OpenAI Responses API, used statelessly (store=false).
	Responses = "responses"
)

// turn is one assistant reply in a protocol-neutral shape.
type turn struct {
	kind  turnKind
	text  string
	calls []call
	model string
	usage *usage // nil when the provider omitted token counts
}

type turnKind int

const (
	turnFinal turnKind = iota // the model finished and text is its answer
	turnTools                 // the model wants calls executed
)

type call struct {
	id, name, arguments string
}

// usage holds provider-reported token counts; either pointer may be nil if absent.
type usage struct{ prompt, completion *int64 }

// toolResult answers one call of the last turn.
type toolResult struct {
	id, output string
}

// protocol drives one conversation. Implementations own the message history: begin
// starts it, build serializes the next request, parse reads a reply (a failure's
// text is the user-visible reason) and results appends the tool outputs.
type protocol interface {
	begin(system, user string)
	build(ctx context.Context, config Config) (*http.Request, error)
	parse(data []byte) (turn, error)
	results(results []toolResult)
}

// newProtocol returns a fresh conversation for the configured protocol.
func (c *Client) newProtocol() protocol {
	switch c.config.Protocol {
	case Messages:
		return &messagesProtocol{}
	case Responses:
		return &responsesProtocol{}
	default:
		return &chatProtocol{}
	}
}

// toolDefinition is the provider-neutral form of a captured-source tool.
type toolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// toolDefinitions derives every protocol's tool list from the one schema in tools.go.
var toolDefinitions = func() []toolDefinition {
	var wrapped []struct {
		Function toolDefinition `json:"function"`
	}
	if err := json.Unmarshal([]byte(toolSchema), &wrapped); err != nil {
		panic("invalid built-in tool schema")
	}
	definitions := make([]toolDefinition, len(wrapped))
	for i, w := range wrapped {
		definitions[i] = w.Function
	}
	return definitions
}()

// reportText trims a model's final message to its JSON object, tolerating a Markdown
// fence or short prose around it. Strict decoding and report validation still follow.
func reportText(text string) []byte {
	start, end := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if start < 0 || end < start {
		return []byte(text)
	}
	return []byte(text[start : end+1])
}
