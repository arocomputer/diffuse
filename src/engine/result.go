package engine

import (
	"bytes"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// What a reviewer hands back, whichever kind it is (the diffuse reviewer, Claude Code or
// Codex). The reviewers import these; they do not import one another.

// Profile identifies the execution protocol and effective limits, excluding secrets.
// Tools names the diffuse reviewer's tools: "bash, report, finish" when the sandboxed
// shell was on, else "read, search, report, finish"; empty for an agent.
type Profile struct {
	Adapter             string `json:"adapter"`
	Endpoint            string `json:"endpoint"`
	Model               string `json:"model"`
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
// Log is what the reviewer did, for the person who ran it: an agent's command line and
// what it printed, or the diffuse reviewer's tool events. It is kept as a plain file
// beside the saved review, never in the record or the JSON output, and never leaves
// the machine. Concluded says the reviewer reached an accepted finish: the diffuse reviewer's
// finish tool was accepted and not withdrawn, or an agent's final report was decoded.
// A report without it is what the run had when it stopped (a provider error, a budget,
// a cancellation) and says nothing about what it did not report, so the verification
// pass drops candidates only from a concluded second pass.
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
