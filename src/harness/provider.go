package harness

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"aro.computer/ai"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness/tools"
)

//go:embed *.go tools/*.go tools/*.mjs
var source embed.FS

// behavior identifies the code that shapes a review, so a saved one is never
// mistaken for one made by different code. Comments and tests don't count.
var behavior = sync.OnceValue(func() []byte {
	hash := sha256.New()
	fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(name, "_test.go") {
			return err
		}
		data, err := source.ReadFile(name)
		if strings.HasSuffix(name, ".go") {
			data = tokens(data)
		}
		fmt.Fprintf(hash, "%s %d\n%s", name, len(data), data)
		return err
	})
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, module := range info.Deps {
			if module.Path == "aro.computer/ai" {
				hash.Write([]byte(module.Version))
			}
		}
	}
	return hash.Sum(nil)
})

// tokens reduces Go source to its code, without comments or spacing.
func tokens(src []byte) []byte {
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(src)), src, nil, 0)
	var out []byte
	for {
		_, kind, text := s.Scan()
		if kind == token.EOF {
			return out
		}
		out = fmt.Appendf(out, "%s %s\n", kind, text)
	}
}

// turn is one complete, validated reply. After a failure it says only how far
// the attempt got and whether it can be repeated.
type turn struct {
	Message    string // Public prose to preview. Empty unless activity is shown.
	Model      string
	Calls      []call
	Usage      engine.TokenUsage
	Received   int
	Rejected   bool
	Retry      bool
	Truncated  bool // The reply hit the output limit, so it's worth only one retry.
	RetryAfter *time.Duration
}

type call struct {
	ID, Name, Arguments string
}

// dialogue proposes the tool calls of one review and never runs them.
type dialogue interface {
	// next sends an update and returns the complete reply. Its errors are safe to show.
	next(context.Context, update, *engine.Stats) (turn, error)
	close()
}

// conversation is a dialogue with a model endpoint. It owns the transcript.
type conversation struct {
	provider ai.Provider
	request  ai.Request
	wire     *wire
	history  history
	preview  bool
	key      string
}

// update is what the next turn adds. Only results stay in the transcript.
type update struct {
	results  []toolResult
	reminder string
	decide   bool // Offer only the tools that record a decision.
}

// app names this build to providers.
func app() string {
	if info, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(info.Main.Version, "v") {
		return "diffuse/" + info.Main.Version
	}
	return "diffuse/dev"
}

// converse opens a conversation without contacting the model provider. A
// ChatGPT session close to expiry is renewed first.
func (c *Client) converse(ctx context.Context, system, user string, diff tools.Result, definitions []tools.Definition) (dialogue, error) {
	if c.config.Protocol == Agent {
		return c.newAgent(ctx, system, user, diff, definitions)
	}
	key := c.config.APIKey
	if c.config.subscription {
		var err error
		if key, err = planKey(ctx, c.config.Timeout); err != nil {
			return nil, err
		}
	}
	target, err := url.Parse(c.config.Endpoint)
	if err != nil {
		return nil, err
	}
	w := &wire{endpoint: target, protocol: c.config.Protocol}
	endpoint := ai.Endpoint{
		Key: key, App: app(), HTTPClient: &http.Client{Transport: w},
		Limits: ai.Limits{Request: maxRequestBytes, Response: maxResponseBytes, Event: maxResponseBytes},
	}
	// A local server can be silent for minutes while it loads a model.
	if stall := max(minStall, c.config.Timeout/4); !net.ParseIP(target.Hostname()).IsLoopback() {
		endpoint.Timeout = ai.Timeout{FirstByte: stall, Idle: stall}
	}
	// Ai recognizes Gemini by its API root, which replays thought signatures.
	root := func(path string) string { return strings.TrimSuffix(c.config.Endpoint, path) }
	conv := &conversation{wire: w, key: key, preview: c.show != nil, history: newHistory(user, diff)}
	switch c.config.Protocol {
	case Responses:
		endpoint.BaseURL = root("/responses")
		options := ai.ResponsesOptions{Reasoning: true}
		if c.config.subscription {
			options.Namespace = "diffuse"
		}
		conv.provider = ai.Responses(endpoint, options)
	case Messages:
		endpoint.BaseURL = root("/messages")
		conv.provider = ai.Anthropic(endpoint)
	default:
		endpoint.BaseURL = root("/chat/completions")
		conv.provider = ai.Chat(endpoint)
	}
	conv.request = ai.Request{Model: c.config.Model, Turn: ai.Turn{
		Instructions: system, Effort: c.profile.ReasoningEffort, MaxTokens: c.config.MaxCompletionTokens,
	}}
	if c.config.subscription {
		conv.request.MaxTokens = 0 // ChatGPT plans set their own and reject ours.
	}
	for _, d := range definitions {
		conv.request.Tools = append(conv.request.Tools, ai.Tool{Name: d.Name, Description: d.Description, Schema: d.Schema})
	}
	// OpenCode Go routes a conversation by a stable, opaque session ID.
	if target.Scheme == "https" && target.Host == "opencode.ai" && strings.HasPrefix(target.Path, "/inference/go/") {
		conv.request.Session = uuid.NewV4().String()
	}
	return conv, nil
}

func (c *conversation) close() {}

// next sends the pending update. Results join the transcript even if the turn
// fails, so a retry needs only a fresh reminder. Its errors are safe to show.
func (c *conversation) next(ctx context.Context, pending update, stats *engine.Stats) (turn, error) {
	c.history.add(pending.results)
	request := c.request
	request.Messages = c.history.messages
	if pending.reminder != "" {
		request.Messages = append(slices.Clip(request.Messages), ai.Message{Role: "user", Text: pending.reminder})
	}
	if pending.decide {
		request.Tools = slices.DeleteFunc(slices.Clone(request.Tools), func(t ai.Tool) bool {
			return t.Name != "report" && t.Name != "recheck" && t.Name != "finish"
		})
	}
	var reply turn
	request.OnStats = func(s ai.Stats) { reply.Received = int(s.Received) }
	c.wire.reset()
	stats.Requests++
	response, err := c.provider.Generate(ctx, request)
	stats.ReceivedBytes += reply.Received
	reply.Rejected = c.wire.status != http.StatusOK
	if ctx.Err() != nil {
		return reply, errors.New("Review stopped")
	}
	if reply.Received > maxResponseBytes || stats.ReceivedBytes > maxReceivedBytes {
		return reply, errors.New("Provider response exceeds byte budget")
	}
	if err != nil {
		reply.Retry, reply.RetryAfter = c.wire.retryable(err)
		return reply, c.wire.explain(err)
	}
	if reply.Usage, err = tokenUsage(response); err != nil {
		return reply, err
	}
	switch {
	case response.Stop == "model_context_window_exceeded":
		return reply, errOverflow
	case response.Outcome == ai.OutcomeTruncated:
		reply.Retry, reply.Truncated, reply.RetryAfter = true, true, new(time.Duration)
		return reply, errors.New("Provider reached the completion token limit")
	case response.Outcome == ai.OutcomeRefused:
		return reply, errors.New("Provider declined the review")
	case response.Outcome == ai.OutcomePaused || response.Stop == "stop_sequence":
		return reply, errors.New("Provider stopped before completing a reply")
	}
	c.history.messages = append(c.history.messages, response.Message)
	c.wire.requireCall = len(response.Message.Calls) == 0
	reply.Model = response.Model
	for _, proposed := range response.Message.Calls {
		reply.Calls = append(reply.Calls, call(proposed))
	}
	if c.preview {
		reply.Message = publicUpdate(response.Message.Text, c.key)
	}
	return reply, nil
}

// tokenUsage keeps missing counts distinct from zero usage.
func tokenUsage(response ai.Reply) (engine.TokenUsage, error) {
	u := response.Usage
	if u == nil {
		return engine.TokenUsage{}, nil
	}
	if u.Input > 1_000_000_000 || u.Output > 1_000_000_000 || u.Cached+u.CacheWrite > u.Input {
		return engine.TokenUsage{}, errors.New("Provider returned invalid usage")
	}
	return engine.TokenUsage{
		PromptTokens: u.Input, CompletionTokens: u.Output, UsageKnown: true,
		CachedInputTokens: u.Cached, CacheWriteTokens: u.CacheWrite,
	}, nil
}

var errOverflow = errors.New("Conversation exceeds the model's context window. Choose a model with a larger one")

// minStall leaves slow models time to start when the review's budget is short.
var minStall = time.Minute

// stalled reports whether the provider went silent for too long.
func stalled(failure *ai.Error) bool {
	return failure.Code == "first_byte_timeout" || failure.Code == "idle_timeout"
}

// explain never quotes err, whose text may echo source or credentials.
func (w *wire) explain(err error) error {
	var failure *ai.Error
	switch {
	case w.oversized || errors.As(err, &failure) && failure.Code == "request_limit":
		return errors.New("Conversation exceeds request byte budget")
	case ai.Overflowed(err):
		return errOverflow
	case failure != nil && stalled(failure):
		return errors.New("Provider stopped responding")
	case w.status != 0 && w.status != http.StatusOK:
		return fmt.Errorf("Provider returned HTTP %d", w.status)
	}
	return errors.New("Invalid or interrupted provider stream")
}

// retryable accepts temporary service and connection failures. Exhausted
// quotas, refusals, malformed turns and local limits would only fail again.
func (w *wire) retryable(err error) (bool, *time.Duration) {
	var failure *ai.Error
	if !errors.As(err, &failure) {
		return false, nil
	}
	retry := w.disconnected || stalled(failure)
	switch w.status {
	case 0:
	case http.StatusOK:
		switch failure.Code {
		case "stream_interrupted", "overloaded_error", "server_error", "rate_limit_exceeded", "rate_limit_error", "timeout":
			retry = true
		}
	case 408, 429, 500, 502, 503, 504, 529:
		retry = failure.Status == w.status &&
			!slices.Contains([]string{"insufficient_quota", "billing_hard_limit_reached", "usage_limit_reached"}, failure.Code)
	}
	return retry, failure.Wait
}

// backoff is the delay before the first retry. It doubles for the second.
var backoff = time.Second

func (t turn) waitRetry(ctx context.Context, retries int) bool {
	if !t.Retry || retries >= 2 || t.Truncated && retries >= 1 {
		return false
	}
	delay := backoff << retries
	if t.RetryAfter != nil {
		delay = *t.RetryAfter
	}
	if deadline, ok := ctx.Deadline(); ok && delay >= time.Until(deadline) {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return ctx.Err() == nil
	}
}

var (
	reasoningTag = regexp.MustCompile(`(?i)</?(?:think(?:ing)?|analysis|reasoning)\b`)
	blankLine    = regexp.MustCompile(`\n\s*\n`)
)

// publicUpdate returns the first paragraph of public prose. Some compatible
// endpoints inline reasoning in text.
func publicUpdate(text, key string) string {
	if key != "" && strings.Contains(text, key) || reasoningTag.MatchString(text) {
		return ""
	}
	first := blankLine.Split(strings.TrimSpace(text), 2)[0]
	if strings.HasPrefix(first, "```") {
		return ""
	}
	if runes := []rune(first); len(runes) > 384 {
		return string(runes[:384])
	}
	return first
}
