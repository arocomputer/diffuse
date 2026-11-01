package diffuse

import (
	"context"
	"net/http"

	"github.com/arocomputer/diffuse/src/agents/share/tools"
)

// Protocol names. Each selects one provider wire format for the same bounded loop.
const (
	// Chat is the OpenAI-style Chat Completions protocol, also spoken by most local servers.
	Chat = "chat"
	// Messages is the Anthropic Messages API.
	Messages = "messages"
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
	turnFinal turnKind = iota // the model stopped with text and no calls
	turnTools                 // the model wants calls executed
)

type call struct {
	id, name, arguments string
}

// usage holds provider-reported token counts; either pointer may be nil if absent.
type usage struct{ prompt, completion *int64 }

// toolResult answers one call of the last turn; isError marks a refusal.
type toolResult struct {
	id, output string
	isError    bool
}

// protocol drives one conversation. Implementations own the message history: begin
// starts it with the tool definitions, build serializes the next request, parse reads
// a reply (a failure's text is the user-visible reason), results appends the tool
// outputs and remind appends the model's last text reply plus a user message.
type protocol interface {
	begin(system, user string, definitions []tools.Definition)
	build(ctx context.Context, config Config) (*http.Request, error)
	parse(data []byte) (turn, error)
	results(results []toolResult)
	remind(text string)
}

// newProtocol returns a fresh conversation for the configured protocol.
func (c *Client) newProtocol() protocol {
	switch c.config.Protocol {
	case Messages:
		return &messagesProtocol{}
	default:
		return &chatProtocol{}
	}
}
