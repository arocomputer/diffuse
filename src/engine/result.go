package engine

import (
	"bytes"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Profile identifies the execution protocol and effective limits, excluding secrets.
type Profile struct {
	Adapter             string `json:"adapter"`
	Endpoint            string `json:"endpoint"`
	Model               string `json:"model"`
	ReasoningEffort     string `json:"reasoning_effort,omitempty"`
	Tools               string `json:"tools,omitempty"`
	MaxRequests         int    `json:"max_requests"`
	MaxToolCalls        int    `json:"max_tool_calls"`
	MaxCompletionTokens int    `json:"max_completion_tokens"`
	TimeoutSeconds      int    `json:"timeout_seconds"`
	Digest              string `json:"digest"`
}

// TokenUsage includes cache reads and writes in PromptTokens. Missing usage
// leaves the known counts intact and clears UsageKnown.
type TokenUsage struct {
	PromptTokens      int64 `json:"prompt_tokens"`
	CompletionTokens  int64 `json:"completion_tokens"`
	CachedInputTokens int64 `json:"cached_input_tokens,omitempty"`
	CacheWriteTokens  int64 `json:"cache_write_tokens,omitempty"`
	UsageKnown        bool  `json:"usage_known"`
}

// Add combines disjoint attempts, preserving incomplete accounting.
func (u *TokenUsage) Add(v TokenUsage) {
	u.PromptTokens += v.PromptTokens
	u.CompletionTokens += v.CompletionTokens
	u.CachedInputTokens += v.CachedInputTokens
	u.CacheWriteTokens += v.CacheWriteTokens
	u.UsageKnown = u.UsageKnown && v.UsageKnown
}

// Stats includes RetryUsage in the overall request and token totals.
type Stats struct {
	Requests      int `json:"requests"`
	Retries       int `json:"retries,omitempty"`
	ToolCalls     int `json:"tool_calls"`
	ReceivedBytes int `json:"received_bytes"`
	TokenUsage
	RetryUsage    *TokenUsage `json:"retry_usage,omitempty"`
	ReportedModel string      `json:"reported_model,omitempty"`
	ClaudeCode    string      `json:"claude_code,omitempty"` // Version that ran the review, if any.
	ElapsedMillis int64       `json:"elapsed_millis"`
}

// AddRetryUsage keeps a separate subtotal for attempts after the initial request of a turn.
func (s *Stats) AddRetryUsage(usage TokenUsage) {
	if s.RetryUsage == nil {
		s.RetryUsage = &usage
		return
	}
	s.RetryUsage.Add(usage)
}

// Result carries the terminal report and execution metadata. Log stays local.
type Result struct {
	Report    report.Report `json:"report"`
	Profile   Profile       `json:"profile"`
	Stats     Stats         `json:"stats"`
	Concluded bool          `json:"concluded"`
	Log       string        `json:"-"`
}

const MaxLog = 64 << 10

// Tail keeps up to MaxLog bytes of tool events plus a truncation marker.
type Tail struct{ buffer []byte }

func (t *Tail) Write(p []byte) (int, error) {
	t.buffer = append(t.buffer, p...)
	if len(t.buffer) > 2*MaxLog {
		// Keep the preceding byte to tell whether the retained text starts on a line boundary.
		t.buffer = append([]byte(nil), t.buffer[len(t.buffer)-MaxLog-1:]...)
	}
	return len(p), nil
}

// String marks truncated logs and skips the leading fragment of a split line.
func (t *Tail) String() string {
	b := t.buffer
	if len(b) <= MaxLog {
		return string(b)
	}
	start := len(b) - MaxLog
	if b[start-1] != '\n' {
		if i := bytes.IndexByte(b[start:], '\n'); i >= 0 {
			start += i + 1
		}
	}
	return "…\n" + string(b[start:])
}
