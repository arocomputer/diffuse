package harness

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func init() { backoff = time.Millisecond }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// offline answers every provider request with reply instead of the network.
func offline(t *testing.T, reply func(r *http.Request, body string) (status int, answer string)) {
	t.Helper()
	original := transport
	t.Cleanup(func() { transport = original })
	transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		status, answer := reply(r, string(body))
		return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"0"}}, Body: io.NopCloser(strings.NewReader(answer)), Request: r}, nil
	})
}

func event(data any) string {
	encoded, _ := json.Marshal(data)
	return "data: " + string(encoded) + "\n\n"
}

func responsesItem(c call) string {
	return event(map[string]any{"type": "response.output_item.done", "item": map[string]string{
		"type": "function_call", "call_id": c.ID, "name": c.Name, "arguments": c.Arguments}})
}

const responsesDone = `data: {"type":"response.completed","response":{"status":"completed","model":"actual","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n"

// replayResponses reads, then reports and finishes with a stream that ends in end.
func replayResponses(t *testing.T, end string, unavailable bool) report.Report {
	t.Helper()
	attempts := 0
	offline(t, func(r *http.Request, body string) (int, string) {
		attempts++
		var request struct {
			Stream, Store bool
			Limit         int `json:"max_output_tokens"`
			Tools         []struct{ Name string }
			Input         []struct {
				Type, Output string
				ID           string `json:"call_id"`
			}
		}
		if json.Unmarshal([]byte(body), &request) != nil || r.URL.String() != "https://example.invalid/v1/responses" ||
			r.Header.Get("Authorization") != "Bearer fake" || !request.Stream || request.Store || request.Limit != 4096 || len(request.Tools) != 5 {
			t.Errorf("unexpected request to %s: %+v", r.URL, request)
		}
		if attempts == 1 {
			return 200, responsesItem(call{"1", "read", readHead}) + responsesDone
		}
		replayed := 0
		for _, item := range request.Input {
			if item.Type == "function_call_output" && item.ID == "1" && strings.Contains(item.Output, "after") {
				replayed++
			}
		}
		if replayed != 1 {
			t.Error("read was not replayed once")
		}
		if unavailable && attempts == 2 {
			return 503, "private failure"
		}
		if attempts == 3 && (!strings.Contains(body, "Completed tool calls: 1") || strings.Contains(body, "private failure")) {
			t.Error("missing or unsafe progress")
		}
		return 200, responsesItem(call{"r", "report", reportArgs("after")}) + responsesItem(call{"2", "finish", finishOne}) + end
	})
	requests := 2
	if unavailable {
		requests++
	}
	client, err := New(Config{Protocol: Responses, Endpoint: "https://example.invalid/v1/responses", Model: "test", APIKey: "fake", MaxRequests: requests})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	result := client.Run(t.Context(), request, source)
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
	if result.Stats.Requests != requests || strings.Contains(result.Log, "Bearer fake") {
		t.Fatalf("unexpected result: %+v", result)
	}
	if end == responsesDone && (result.Stats.UsageKnown == unavailable || result.Stats.ReportedModel != "actual" || result.Stats.ReceivedBytes <= 0) {
		t.Fatalf("missing provider metadata: %+v", result.Stats)
	}
	return result.Report
}

func TestResponsesReplaysReadBeforeReportAndFinish(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		if r := replayResponses(t, responsesDone, unavailable); r.Outcome != report.Completed || len(r.Findings) != 1 || r.Findings[0].Evidence != "after" {
			t.Fatalf("unexpected report: %+v", r)
		}
	}
}

func TestResponsesRejectsUnsafeFinish(t *testing.T) {
	for name, end := range map[string]string{
		"truncated":    "",
		"unterminated": strings.TrimSuffix(responsesDone, "\n"),
		"duplicate":    responsesItem(call{"2", "finish", finishOne}) + responsesDone,
		"refusal":      event(map[string]string{"type": "response.refusal.done"}) + responsesDone,
		"oversized":    ":" + strings.Repeat("x", maxResponseBytes) + "\n\n" + responsesDone,
	} {
		t.Run(name, func(t *testing.T) {
			if r := replayResponses(t, end, false); r.Outcome != report.Partial || len(r.ReviewedFiles) != 1 || len(r.Findings) != 0 {
				t.Fatalf("unexpected report: %+v", r)
			}
		})
	}
}

func TestOpenCodeGoKeepsASessionPerReview(t *testing.T) {
	turns := []string{chatTurn(call{"1", "read", readHead}), chatTurn(call{"2", "finish", finishDone})}
	session := ""
	offline(t, func(r *http.Request, body string) (int, string) {
		id := r.Header.Get("x-opencode-session")
		if !strings.Contains(body, `"reasoning_effort":"low"`) || !strings.Contains(body, `"max_completion_tokens":16384`) ||
			id == "" || session != "" && session != id || !strings.HasPrefix(r.UserAgent(), "diffuse/") {
			t.Errorf("wrong OpenCode Go request, session %q then %q", session, id)
		}
		session = id
		answer := turns[0]
		turns = turns[1:]
		return 200, answer
	})
	client, err := New(Config{Endpoint: "https://opencode.ai/inference/go/openai/v1/chat/completions", Model: "deepseek-v4.1-flash", APIKey: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	if r := client.Run(t.Context(), request, source); !r.Concluded || r.Report.Outcome != report.Completed {
		t.Fatalf("Go conversation failed: %+v", r)
	}
}

func TestGeminiThoughtSignaturesReturnWithTheirCalls(t *testing.T) {
	signed := strings.Replace(chatTurn(call{"1", "read", readHead}), `"function":{`, `"extra_content":{"google":{"thought_signature":"signed"}},"function":{`, 1)
	turns := []string{signed, chatTurn(call{"2", "finish", finishDone})}
	var bodies []string
	offline(t, func(_ *http.Request, body string) (int, string) {
		bodies = append(bodies, body)
		return 200, turns[len(bodies)-1]
	})
	client, err := New(Config{Endpoint: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", Model: "gemini", APIKey: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	if r := client.Run(t.Context(), request, source); !r.Concluded || len(bodies) != 2 || !strings.Contains(bodies[1], `"thought_signature":"signed"`) {
		t.Fatalf("signature was not replayed: %+v", r.Report)
	}
}

func TestProviderRequestsIgnoreProxySettings(t *testing.T) {
	if direct().Proxy != nil {
		t.Fatal("provider requests could be sent through a proxy")
	}
}

func TestOnlyTemporaryConnectionFailuresAreRetried(t *testing.T) {
	for name, tc := range map[string]struct {
		err      error
		attempts int
	}{
		"refused":     {&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, 3},
		"reset":       {&net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, 3},
		"closed":      {io.EOF, 3},
		"busy DNS":    {&net.DNSError{Err: "try again", IsTemporary: true}, 3},
		"no host":     {&net.DNSError{Err: "no such host", IsNotFound: true}, 1},
		"certificate": {x509.UnknownAuthorityError{}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			original := transport
			defer func() { transport = original }()
			attempts := 0
			transport = roundTrip(func(*http.Request) (*http.Response, error) {
				attempts++
				return nil, tc.err
			})
			client, err := New(Config{Endpoint: "https://example.invalid/v1/chat/completions", Model: "test", APIKey: "fake"})
			if err != nil {
				t.Fatal(err)
			}
			request, source := reviewInput()
			if r := client.Run(t.Context(), request, source); attempts != tc.attempts || r.Stats.Requests != attempts || r.Report.Outcome != report.Failed {
				t.Fatalf("%d attempts: %+v", attempts, r.Report)
			}
		})
	}
}

// silence is a response body that sends nothing until the request is cancelled.
type silence struct{ ctx context.Context }

func (s silence) Read([]byte) (int, error) {
	<-s.ctx.Done()
	return 0, s.ctx.Err()
}

func (silence) Close() error { return nil }

func TestStalledReplyIsRetriedWithinTheReview(t *testing.T) {
	original, wait, floor := transport, backoff, minStall
	backoff, minStall = time.Millisecond, time.Millisecond
	defer func() { transport, backoff, minStall = original, wait, floor }()
	attempts := 0
	transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		attempts++
		switch attempts {
		case 1: // No response at all.
			<-r.Context().Done()
			return nil, r.Context().Err()
		case 2: // A response that goes quiet.
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: silence{r.Context()}}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(chatTurn(call{"1", "finish", finishDone})))}, nil
	})
	client, err := New(Config{Endpoint: "https://example.invalid/v1/chat/completions", Model: "test", APIKey: "fake", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	if r := client.Run(t.Context(), request, source); !r.Concluded || r.Stats.Retries != 2 {
		t.Fatalf("%d attempts: %+v", attempts, r.Report)
	}
}

func TestContextOverflowIsExplainedWithoutQuotingTheProvider(t *testing.T) {
	offline(t, func(*http.Request, string) (int, string) {
		return 400, `{"error":{"message":"maximum context length exceeded by PRIVATE SOURCE"}}`
	})
	client, err := New(Config{Endpoint: "https://example.invalid/v1/chat/completions", Model: "test", APIKey: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	if r := client.Run(t.Context(), request, source); r.Stats.Requests != 1 || r.Report.Reason != errOverflow.Error() {
		t.Fatalf("%+v", r)
	}
}
