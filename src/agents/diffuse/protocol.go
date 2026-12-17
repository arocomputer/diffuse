package diffuse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/arocomputer/diffuse/src/agents/share/tools"
	"github.com/arocomputer/diffuse/src/engine"
)

// Protocol names. Each selects one provider wire format for the same bounded loop.
const (
	// Chat is the OpenAI-style Chat Completions protocol, also spoken by most local servers.
	Chat = "chat"
	// Messages is the Anthropic Messages API.
	Messages = "messages"
	// Responses uses the bundled TypeScript client on Bun.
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

// conversation retains the provider history for one review. A complete batch
// reaches the tool session only after the provider finishes the turn.
type conversation interface {
	next(context.Context, *engine.Stats) (turn, error)
	results([]toolResult)
	remind(string)
	close()
}

// wire describes a nonstreaming HTTP conversation.
type wire interface {
	begin(system, user string, definitions []tools.Definition)
	build(ctx context.Context, config Config) (*http.Request, error)
	parse(data []byte) (turn, error)
	results([]toolResult)
	remind(string)
}

type direct struct {
	wire
	client *Client
}

// start binds one provider to the prepared instructions and tool list.
func (c *Client) start(ctx context.Context, system, user string, definitions []tools.Definition) (conversation, error) {
	if c.config.Protocol == Responses {
		return c.startWorker(ctx, system, user, definitions)
	}
	var w wire = &chatProtocol{}
	if c.config.Protocol == Messages {
		w = &messagesProtocol{}
	}
	w.begin(system, user, definitions)
	return &direct{w, c}, nil
}

func (d *direct) close() {}

// next sends a bounded JSON request over the client shared by reviews.
func (d *direct) next(ctx context.Context, stats *engine.Stats) (turn, error) {
	req, err := d.build(ctx, d.client.config)
	if err != nil {
		return turn{}, err
	}
	stats.Requests++
	response, err := d.client.http.Do(req)
	if err != nil {
		return turn{}, errors.New("Provider request failed")
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	stats.ReceivedBytes += len(data)
	if response.StatusCode != http.StatusOK {
		return turn{}, fmt.Errorf("Provider returned HTTP %d", response.StatusCode)
	}
	if readErr != nil || len(data) > maxResponseBytes || stats.ReceivedBytes > maxReceivedBytes {
		return turn{}, errors.New("Provider response exceeds byte budget or could not be read")
	}
	if err := tools.ValidJSON(data); err != nil {
		return turn{}, errors.New("Provider returned malformed JSON")
	}
	return d.parse(data)
}
