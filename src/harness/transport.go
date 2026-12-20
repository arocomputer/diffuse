package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"syscall"
)

// transport carries every model and sign-in request. It ignores the proxy
// environment variables, so requests go straight to the configured endpoint.
// Tests replace it to stay offline.
var transport http.RoundTripper = direct()

func direct() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}

// wire pins every turn to the exact configured URL, including custom gateway
// paths, and adds the request settings Ai leaves to applications. It records
// how the latest attempt ended because Ai's errors may quote the provider.
type wire struct {
	endpoint    *url.URL
	protocol    string
	requireCall bool // Chat only. The previous reply was prose.

	status       int // Zero until response headers arrive.
	disconnected bool
	oversized    bool
}

func (w *wire) reset() { w.status, w.disconnected, w.oversized = 0, false, false }

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	payload, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err == nil {
		switch w.protocol {
		case Chat:
			payload, err = chatBody(payload, w.requireCall)
		case Messages:
			payload, err = messagesBody(payload)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(payload) > maxRequestBytes {
		w.oversized = true
		return nil, errors.New("request exceeds byte budget")
	}
	out := r.Clone(r.Context())
	out.URL, out.Host = w.endpoint, w.endpoint.Host
	out.ContentLength = int64(len(payload))
	out.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(payload)), nil }
	out.Body, _ = out.GetBody()
	out.Header.Set("Accept-Encoding", "identity")
	res, err := transport.RoundTrip(out)
	if err != nil {
		w.disconnected = temporary(err)
		return nil, err
	}
	w.status = res.StatusCode
	return res, nil
}

// temporary separates a dropped connection from a bad address or certificate.
func temporary(err error) bool {
	for _, target := range []error{syscall.ECONNRESET, syscall.ECONNREFUSED, syscall.ETIMEDOUT, syscall.EPIPE, io.EOF, io.ErrUnexpectedEOF} {
		if errors.Is(err, target) {
			return true
		}
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return dns.IsTemporary || dns.IsTimeout
	}
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

type object = map[string]json.RawMessage

// chatBody adds strict schemas, disables retention and uses the current name
// for the output limit.
func chatBody(payload []byte, requireCall bool) ([]byte, error) {
	var body object
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, err
	}
	var offered []struct {
		Type     string `json:"type"`
		Function object `json:"function"`
	}
	if err := json.Unmarshal(body["tools"], &offered); err != nil {
		return nil, err
	}
	for _, tool := range offered {
		tool.Function["strict"] = json.RawMessage("true")
	}
	encoded, err := encode(offered)
	if err != nil {
		return nil, err
	}
	body["tools"] = encoded
	body["store"] = json.RawMessage("false")
	body["max_completion_tokens"] = body["max_tokens"]
	delete(body, "max_tokens")
	if requireCall {
		body["tool_choice"] = json.RawMessage(`"required"`)
	}
	return encode(body)
}

// messagesBody moves the cache marker off a trailing reminder. Anthropic
// caches through the marked block and the reminder changes on every turn.
func messagesBody(payload []byte) ([]byte, error) {
	var body object
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, err
	}
	var messages []json.RawMessage
	if err := json.Unmarshal(body["messages"], &messages); err != nil || len(messages) == 0 {
		return payload, err
	}
	var last struct {
		Role    string   `json:"role"`
		Content []object `json:"content"`
	}
	if err := json.Unmarshal(messages[len(messages)-1], &last); err != nil {
		return nil, err
	}
	n := len(last.Content)
	if n < 2 || !slices.Equal(last.Content[n-1]["type"], []byte(`"text"`)) || last.Content[n-1]["cache_control"] == nil {
		return payload, nil
	}
	last.Content[n-2]["cache_control"] = last.Content[n-1]["cache_control"]
	delete(last.Content[n-1], "cache_control")
	var err error
	if messages[len(messages)-1], err = encode(last); err != nil {
		return nil, err
	}
	if body["messages"], err = encode(messages); err != nil {
		return nil, err
	}
	return encode(body)
}

// encode skips HTML escaping, which would inflate source in the byte budget.
func encode(v any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(v)
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), err
}
