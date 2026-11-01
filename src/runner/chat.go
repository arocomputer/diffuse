// Package runner executes bounded model investigations without granting host tools.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

const maxRequestBytes = 2 << 20
const maxResponseBytes = 1 << 20
const maxReceivedBytes = 8 << 20

// Config is operator-owned execution configuration, never repository-discovered.
// Endpoint is the exact request URL of the chosen protocol. APIKey is never sent to the model.
type Config struct {
	// Protocol is Chat (default), Messages or Responses.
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
}

// Profile identifies the execution protocol and effective limits, excluding secrets.
type Profile struct {
	Adapter             string `json:"adapter"`
	Endpoint            string `json:"endpoint"`
	Model               string `json:"model"`
	MaxRequests         int    `json:"max_requests"`
	MaxToolCalls        int    `json:"max_tool_calls"`
	MaxCompletionTokens int    `json:"max_completion_tokens"`
	TimeoutSeconds      int    `json:"timeout_seconds"`
	Digest              string `json:"digest"`
}

// Stats counts local work and optional provider-reported token usage, not money.
type Stats struct {
	Requests         int    `json:"requests"`
	ToolCalls        int    `json:"tool_calls"`
	ReceivedBytes    int    `json:"received_bytes"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	UsageKnown       bool   `json:"usage_known"`
	ReportedModel    string `json:"reported_model,omitempty"`
	ElapsedMillis    int64  `json:"elapsed_millis"`
}

// Result always carries honest terminal status, including invalid-output failures.
// Raw transcripts/provider errors are deliberately not retained or returned.
type Result struct {
	Report  core.ReviewReport `json:"report"`
	Profile Profile           `json:"profile"`
	Stats   Stats             `json:"stats"`
}

// Client is a single explicitly selected endpoint; there are no retries/fallbacks.
type Client struct {
	config  Config
	profile Profile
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
	case Chat, Messages, Responses:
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
		config.MaxRequests = 12
	}
	if config.MaxToolCalls == 0 {
		config.MaxToolCalls = 64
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
	profile := Profile{Adapter: config.Protocol + "-v1", Endpoint: config.Endpoint, Model: config.Model, MaxRequests: config.MaxRequests, MaxToolCalls: config.MaxToolCalls, MaxCompletionTokens: config.MaxCompletionTokens, TimeoutSeconds: int(config.Timeout / time.Second)}
	data, _ := json.Marshal(struct {
		Profile                                    Profile
		Prompt, Tools                              string
		RequestBytes, ResponseBytes, ReceivedBytes int
	}{profile, reviewPrompt, toolSchema, maxRequestBytes, maxResponseBytes, maxReceivedBytes})
	hash := sha256.Sum256(data)
	profile.Digest = hex.EncodeToString(hash[:])
	transport := config.Transport
	if transport == nil {
		transport = &http.Transport{DialContext: (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 1, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	}
	return &Client{config: config, profile: profile, http: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Run gives the model only admitted context and bounded read/search capabilities.
// The caller must independently validate its report before any publication.
func (c *Client) Run(parent context.Context, request core.ReviewRequest, source *workspace.Source, exclusions []workspace.Exclusion) (result Result) {
	started := time.Now()
	result.Profile = c.profile
	result.Stats.UsageKnown = true
	result.Report = core.ReviewReport{Identity: request.Identity, Outcome: core.Failed, Reason: "Investigation did not finish"}
	ctx, cancel := context.WithTimeout(parent, c.config.Timeout)
	defer cancel()
	defer func() { result.Stats.ElapsedMillis = time.Since(started).Milliseconds() }()
	fail := func(reason string) Result {
		result.Report = core.ReviewReport{Identity: request.Identity, Outcome: core.Failed, Reason: reason}
		if parent.Err() != nil {
			result.Report.Outcome, result.Report.Reason = core.Cancelled, "Review cancelled"
		} else if ctx.Err() != nil {
			result.Report.Reason = "Review time budget exceeded"
		}
		return result
	}
	if source == nil {
		return fail("Captured source is required")
	}
	input, err := json.Marshal(struct {
		Request    core.ReviewRequest    `json:"request"`
		Files      []workspace.Entry     `json:"files"`
		Exclusions []workspace.Exclusion `json:"exclusions"`
	}{request, source.Manifest(), exclusions})
	if err != nil || len(input) > maxRequestBytes {
		return fail("Review input exceeds request byte budget")
	}
	proto := c.newProtocol()
	proto.begin(reviewPrompt, string(input))
	usageComplete := true
	for result.Stats.Requests < c.config.MaxRequests {
		if ctx.Err() != nil {
			return fail("Review stopped")
		}
		httpRequest, err := proto.build(ctx, c.config)
		if err != nil {
			return fail(err.Error())
		}
		result.Stats.Requests++
		// Until a usage-bearing reply arrives, this request may have incurred unknown cost.
		result.Stats.UsageKnown = false
		response, err := c.http.Do(httpRequest)
		if err != nil {
			return fail("Provider request failed")
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
		response.Body.Close()
		result.Stats.ReceivedBytes += len(data)
		if response.StatusCode != http.StatusOK {
			return fail(fmt.Sprintf("Provider returned HTTP %d", response.StatusCode))
		}
		if readErr != nil || len(data) > maxResponseBytes || result.Stats.ReceivedBytes > maxReceivedBytes {
			return fail("Provider response exceeds byte budget or could not be read")
		}
		if err := uniqueJSON(data); err != nil {
			return fail("Provider returned malformed JSON")
		}
		reply, err := proto.parse(data)
		if err != nil {
			return fail(err.Error())
		}
		if reply.usage == nil || reply.usage.prompt == nil || reply.usage.completion == nil {
			usageComplete = false
		} else {
			if *reply.usage.prompt < 0 || *reply.usage.prompt > 1_000_000_000 || *reply.usage.completion < 0 || *reply.usage.completion > 1_000_000_000 {
				return fail("Provider returned invalid usage")
			}
			result.Stats.PromptTokens += *reply.usage.prompt
			result.Stats.CompletionTokens += *reply.usage.completion
		}
		result.Stats.UsageKnown = usageComplete
		result.Stats.ReportedModel = reply.model
		switch reply.kind {
		case turnFinal:
			var report core.ReviewReport
			if err := decodeStrict(reportText(reply.text), &report); err != nil {
				return fail("Agent returned an invalid report document")
			}
			if err := core.ValidateReport(request, report); err != nil {
				return fail("Agent report failed identity, evidence or coverage validation")
			}
			if ctx.Err() != nil {
				return fail("Review stopped")
			}
			result.Report = report
			return result
		case turnTools:
			if len(reply.calls) == 0 || len(reply.calls) > 8 || result.Stats.ToolCalls+len(reply.calls) > c.config.MaxToolCalls {
				return fail("Agent exceeded tool call budget or returned invalid tool state")
			}
			ids := map[string]bool{}
			outputs := make([]toolResult, 0, len(reply.calls))
			for _, tool := range reply.calls {
				if ctx.Err() != nil {
					return fail("Review stopped")
				}
				if tool.id == "" || len(tool.id) > 200 || strings.IndexFunc(tool.id, unicode.IsControl) >= 0 || ids[tool.id] {
					return fail("Agent returned invalid or duplicate tool call identity")
				}
				ids[tool.id] = true
				result.Stats.ToolCalls++
				outputs = append(outputs, toolResult{id: tool.id, output: executeTool(ctx, source, tool.name, tool.arguments)})
			}
			proto.results(outputs)
		}
	}
	return fail("Review request budget exhausted before a validated report")
}

// Close releases idle provider connections; it does not cancel an active Run.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Profile returns credential-free effective execution identity for durable jobs.
func (c *Client) Profile() Profile { return c.profile }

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
	Model               string            `json:"model"`
	Messages            []message         `json:"messages"`
	Tools               json.RawMessage   `json:"tools"`
	MaxCompletionTokens int               `json:"max_completion_tokens"`
	ResponseFormat      map[string]string `json:"response_format"`
	Store               bool              `json:"store"`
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

// AddStats sums two executions' work counters, for a review plus its verification.
// Token totals stay known only if both are known.
func AddStats(a, b Stats) Stats {
	a.Requests += b.Requests
	a.ToolCalls += b.ToolCalls
	a.ReceivedBytes += b.ReceivedBytes
	a.PromptTokens += b.PromptTokens
	a.CompletionTokens += b.CompletionTokens
	a.UsageKnown = a.UsageKnown && b.UsageKnown
	a.ElapsedMillis += b.ElapsedMillis
	return a
}
