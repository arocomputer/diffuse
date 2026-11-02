// Package diffuse is the built-in reviewer: a bounded model loop over the frozen source
// with the review tools of tools.Session (read, search, report, finish; or, where the
// host can sandbox a process, bash in place of read and search), speaking OpenAI-style
// Chat Completions (this file) or Anthropic Messages (messages.go) to the provider the
// operator chose. The model gets the diff up front (brief.go), no network tool and no
// host filesystem, and the report is what the tools accepted, never a document the
// model wrote.
package diffuse

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/agents/share/sandbox"
	"github.com/arocomputer/diffuse/src/agents/share/tools"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

const maxRequestBytes = 2 << 20
const maxResponseBytes = 1 << 20
const maxReceivedBytes = 8 << 20

// environment is appended to the instructions: the one line that names the tools.
const environment = "Your tools: read and search give you the frozen base and head source; report records one confirmed finding; finish ends the review."

// bashEnvironment is the same line when the sandboxed shell replaces read and search.
const bashEnvironment = "Your tools: bash runs one shell command in the read-only review directory (base/ before the change, head/ after, change.diff, change.json), with no network; use it to explore. report records one confirmed finding; finish ends the review."

// closing follows the review data in the first message, so the task comes last.
const closing = "Review the change above with the tools: read every changed file, report each defect you confirm, then call finish."

// reminder answers a text reply that arrives before finish was accepted, once.
const reminder = "The review has no result yet. Continue investigating with the tools and report each confirmed defect, then call finish with outcome completed or partial."

// Config is operator-owned execution configuration, never repository-discovered.
// Endpoint is the exact request URL of the chosen protocol. APIKey is never sent to the model.
type Config struct {
	// Protocol is Chat (default) or Messages.
	Protocol            string
	Endpoint            string
	Model               string
	APIKey              string
	MaxRequests         int
	MaxToolCalls        int
	MaxCompletionTokens int
	Timeout             time.Duration
	// Transport is optional trusted HTTP plumbing, primarily for offline tests.
	// A custom transport is responsible for honoring context and TLS security.
	Transport http.RoundTripper
	// Shell, when set, gives the model the sandboxed bash tool over a materialized
	// copy of the source in place of read and search. agents.Open sets it when the
	// sandbox works on this host; nil keeps the four tools over the frozen source.
	Shell *sandbox.Shell
}

// Client is a single explicitly selected endpoint; there are no retries/fallbacks.
type Client struct {
	config  Config
	profile engine.Profile
	http    *http.Client
}

// New validates configuration before source capture or provider disclosure.
// HTTPS is required except for literal loopback HTTP; redirects and proxies are disabled.
// Responses are not streamed, so only the Timeout bounds a slow completion.
func New(config Config) (*Client, error) {
	u, err := url.Parse(config.Endpoint)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(config.Endpoint, "#") || u.Opaque != "" {
		return nil, fmt.Errorf("endpoint must be an absolute URL without credentials, query or fragment")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || ip == nil || !ip.IsLoopback() {
			return nil, fmt.Errorf("endpoint requires HTTPS or literal loopback HTTP")
		}
	}
	switch config.Protocol {
	case "":
		config.Protocol = Chat
	case Chat, Messages:
	default:
		return nil, fmt.Errorf("unsupported protocol %q", config.Protocol)
	}
	if config.Model == "" || len(config.Model) > 200 || strings.IndexFunc(config.Model, unicode.IsSpace) >= 0 || strings.IndexFunc(config.Model, unicode.IsControl) >= 0 {
		return nil, fmt.Errorf("model must be an explicit nonempty identifier")
	}
	if strings.ContainsAny(config.APIKey, "\r\n") || len(config.APIKey) > 8192 {
		return nil, fmt.Errorf("invalid API credential")
	}
	if config.MaxRequests == 0 {
		config.MaxRequests = 48
	}
	if config.MaxToolCalls == 0 {
		config.MaxToolCalls = 256
	}
	if config.MaxCompletionTokens == 0 {
		config.MaxCompletionTokens = 4096
	}
	if config.Timeout == 0 {
		config.Timeout = 5 * time.Minute
	}
	if config.MaxRequests < 1 || config.MaxRequests > 64 || config.MaxToolCalls < 1 || config.MaxToolCalls > 512 || config.MaxCompletionTokens < 1 || config.MaxCompletionTokens > 16384 || config.Timeout < time.Second || config.Timeout > time.Hour || config.Timeout%time.Second != 0 {
		return nil, fmt.Errorf("execution limits are outside supported bounds")
	}
	definitions := tools.Tools(config.Shell != nil)
	names := make([]string, 0, len(definitions))
	for _, tool := range definitions {
		names = append(names, tool.Name)
	}
	profile := engine.Profile{Adapter: config.Protocol + "-v1", Endpoint: config.Endpoint, Model: config.Model, Tools: strings.Join(names, ", "), MaxRequests: config.MaxRequests, MaxToolCalls: config.MaxToolCalls, MaxCompletionTokens: config.MaxCompletionTokens, TimeoutSeconds: int(config.Timeout / time.Second)}
	// The digest changes with the instructions and the tool contract, so review IDs do too.
	data, _ := json.Marshal(struct {
		Profile                                               engine.Profile
		System, Closing, Reminder                             string
		Tools                                                 []tools.Definition
		RequestBytes, ResponseBytes, ReceivedBytes, DiffBytes int
	}{profile, system(config.Shell != nil), closing, reminder, definitions, maxRequestBytes, maxResponseBytes, maxReceivedBytes, maxDiffBytes})
	hash := sha256.Sum256(data)
	profile.Digest = hex.EncodeToString(hash[:])
	transport := config.Transport
	if transport == nil {
		transport = &http.Transport{DialContext: (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 1, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	}
	return &Client{config: config, profile: profile, http: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// system is the system prompt: the shared instructions plus the environment line of
// the mode in use.
func system(bash bool) string {
	if bash {
		return share.Instructions + "\n" + bashEnvironment
	}
	return share.Instructions + "\n" + environment
}

// Run gives the model only admitted context and the session's tools, and returns what
// the session accepted. The run ends when finish is accepted (the result is then
// Concluded), at the request or tool-call budget, or on a provider error; a session
// that read changed files but never finished yields a partial report with the findings
// so far, one that read none yields a failed one. The caller must independently
// validate the report.
func (c *Client) Run(parent context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) (result engine.Result) {
	started := time.Now()
	result.Profile = c.profile
	result.Stats.UsageKnown = true
	result.Report = report.Report{Identity: request.Identity, Outcome: report.Failed, Reason: "Investigation did not finish"}
	ctx, cancel := context.WithTimeout(parent, c.config.Timeout)
	defer cancel()
	defer func() { result.Stats.ElapsedMillis = time.Since(started).Milliseconds() }()
	fail := func(reason string) engine.Result {
		result.Report = report.Report{Identity: request.Identity, Outcome: report.Failed, Reason: reason}
		if parent.Err() != nil {
			result.Report.Outcome, result.Report.Reason = report.Cancelled, "Review cancelled"
		} else if ctx.Err() != nil {
			result.Report.Reason = "Review time budget exceeded"
		}
		return result
	}
	if source == nil {
		return fail("Captured source is required")
	}
	events := &engine.Tail{}
	defer func() { result.Log = events.String() }()
	session := tools.NewSession(source, request, exclusions, tools.Limits{Calls: c.config.MaxToolCalls}, events)
	if c.config.Shell != nil {
		// bash needs the source on disk: a private, read-only copy that is deleted
		// with the run, holding exactly what the first message describes.
		dir, err := os.MkdirTemp("", "diffuse-review-")
		if err != nil {
			return fail("Could not create the review directory")
		}
		defer os.RemoveAll(dir)
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			return fail("Could not create the review directory")
		}
		if err := source.Materialize(dir); err != nil {
			return fail("Could not materialize the captured source")
		}
		if err := capture.WriteChange(dir, request, exclusions); err != nil {
			return fail("Could not write the change description")
		}
		session.UseBash(c.config.Shell, dir)
	}
	// conclude ends a run that did not finish: with what was read, or as a failure.
	conclude := func(reason string) engine.Result {
		// An accepted finish from a response that then failed must not read as complete.
		session.Withdraw()
		report := session.Report()
		if parent.Err() != nil || len(report.ReviewedFiles) == 0 {
			return fail(reason)
		}
		result.Report = report
		return result
	}
	input, err := json.Marshal(newBrief(request, source, exclusions))
	if err != nil || len(input) > maxRequestBytes {
		return fail("Review input exceeds request byte budget")
	}
	proto := c.newProtocol()
	proto.begin(system(c.config.Shell != nil), string(input)+"\n\n"+closing, session.Definitions())
	usageComplete := true
	reminded := false
	for result.Stats.Requests < c.config.MaxRequests {
		if ctx.Err() != nil {
			return conclude("Review stopped")
		}
		httpRequest, err := proto.build(ctx, c.config)
		if err != nil {
			return conclude(err.Error())
		}
		result.Stats.Requests++
		// Until a usage-bearing reply arrives, this request may have incurred unknown cost.
		result.Stats.UsageKnown = false
		response, err := c.http.Do(httpRequest)
		if err != nil {
			return conclude("Provider request failed")
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
		response.Body.Close()
		result.Stats.ReceivedBytes += len(data)
		if response.StatusCode != http.StatusOK {
			return conclude(fmt.Sprintf("Provider returned HTTP %d", response.StatusCode))
		}
		if readErr != nil || len(data) > maxResponseBytes || result.Stats.ReceivedBytes > maxReceivedBytes {
			return conclude("Provider response exceeds byte budget or could not be read")
		}
		if err := tools.ValidJSON(data); err != nil {
			return conclude("Provider returned malformed JSON")
		}
		reply, err := proto.parse(data)
		if err != nil {
			return conclude(err.Error())
		}
		if reply.usage == nil || reply.usage.prompt == nil || reply.usage.completion == nil {
			usageComplete = false
		} else {
			if *reply.usage.prompt < 0 || *reply.usage.prompt > 1_000_000_000 || *reply.usage.completion < 0 || *reply.usage.completion > 1_000_000_000 {
				return conclude("Provider returned invalid usage")
			}
			result.Stats.PromptTokens += *reply.usage.prompt
			result.Stats.CompletionTokens += *reply.usage.completion
		}
		result.Stats.UsageKnown = usageComplete
		result.Stats.ReportedModel = reply.model
		switch reply.kind {
		case turnFinal:
			if reminded {
				return conclude("The reviewer answered in prose without calling finish")
			}
			reminded = true
			proto.remind(reminder)
		case turnTools:
			if len(reply.calls) == 0 || len(reply.calls) > 8 || result.Stats.ToolCalls+len(reply.calls) > c.config.MaxToolCalls {
				return conclude("Agent exceeded tool call budget or returned invalid tool state")
			}
			ids := map[string]bool{}
			outputs := make([]toolResult, 0, len(reply.calls))
			refused := false
			for _, tool := range reply.calls {
				if ctx.Err() != nil {
					return conclude("Review stopped")
				}
				if tool.id == "" || len(tool.id) > 200 || strings.IndexFunc(tool.id, unicode.IsControl) >= 0 || ids[tool.id] {
					return conclude("Agent returned invalid or duplicate tool call identity")
				}
				ids[tool.id] = true
				result.Stats.ToolCalls++
				answer := session.Call(ctx, tool.name, []byte(tool.arguments))
				outputs = append(outputs, toolResult{id: tool.id, output: answer.Text, isError: answer.IsError})
				refused = refused || tool.name == "report" && answer.IsError
			}
			if refused {
				// The run never ends on a refusal the model has not seen: a finish in
				// this response is withdrawn, whether it came before or after.
				session.Withdraw()
				for i, tool := range reply.calls {
					if tool.name == "finish" && !outputs[i].isError {
						outputs[i] = toolResult{id: tool.id, output: "finish withdrawn: a report in this response was refused; correct or abandon it, then call finish again", isError: true}
					}
				}
			}
			proto.results(outputs)
			if session.Finished() {
				if ctx.Err() != nil {
					return conclude("Review stopped")
				}
				result.Report = session.Report()
				result.Concluded = true
				return result
			}
		}
	}
	return conclude("Review request budget exhausted before the reviewer finished")
}

// Close releases idle provider connections; it does not cancel an active Run.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Profile returns credential-free effective execution identity for durable jobs.
func (c *Client) Profile() engine.Profile { return c.profile }

// Wire types intentionally implement only the documented nonstreaming text protocol.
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
