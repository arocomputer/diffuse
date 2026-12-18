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
// Log holds local tool events. Concluded requires an accepted finish.
type Result struct {
	Report    report.Report `json:"report"`
	Profile   Profile       `json:"profile"`
	Stats     Stats         `json:"stats"`
	Concluded bool          `json:"concluded"`
	Log       string        `json:"-"`
}

// MaxLog bounds a Log: a Tail keeps about the last MaxLog bytes written to it.
const MaxLog = 64 << 10

// Tail is a writer that keeps only the end of what it receives, so a chatty reviewer
// cannot grow memory and the end of a run, where the error is, survives.
type Tail struct{ buffer []byte }

func (t *Tail) Write(p []byte) (int, error) {
	t.buffer = append(t.buffer, p...)
	if len(t.buffer) > 2*MaxLog {
		t.buffer = append([]byte(nil), t.buffer[len(t.buffer)-MaxLog:]...)
	}
	return len(p), nil
}

// String returns the retained text; when the start was dropped, it begins at the next
// line with an ellipsis line before it.
func (t *Tail) String() string {
	b := t.buffer
	if len(b) <= MaxLog {
		return string(b)
	}
	b = b[len(b)-MaxLog:]
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	return "…\n" + string(b)
}
