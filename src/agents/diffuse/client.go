// Package diffuse reviews a captured change through a bounded tool session.
// Only findings accepted by the session enter the report.
package diffuse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/agents/share/sandbox"
	"github.com/arocomputer/diffuse/src/agents/share/tools"
	"github.com/arocomputer/diffuse/src/engine"
)

const maxRequestBytes = 2 << 20
const maxResponseBytes = 1 << 20
const maxReceivedBytes = 8 << 20

// Config is operator-owned execution configuration, never repository-discovered.
type Config struct {
	Protocol            string // Defaults to Chat.
	Endpoint            string
	Model               string
	APIKey              string
	MaxRequests         int
	MaxToolCalls        int
	MaxCompletionTokens int
	Timeout             time.Duration
	// Transport is optional trusted HTTP plumbing for Chat and Messages tests.
	// A custom transport is responsible for honoring context and TLS security.
	Transport http.RoundTripper
	// Shell replaces read and search for sandboxed Chat and Messages sessions.
	Shell *sandbox.Shell
}

// Client is a single explicitly selected endpoint; there are no retries/fallbacks.
type Client struct {
	config  Config
	profile engine.Profile
	http    *http.Client
	bun     string
}

// New validates configuration before source capture or provider disclosure.
// HTTPS is required except for literal loopback HTTP; redirects and proxies are disabled.
// The Responses worker requires an absolute Bun executable on the operator PATH.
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
	var bun string
	switch config.Protocol {
	case "":
		config.Protocol = Chat
	case Chat, Messages:
	case Responses:
		if !strings.HasSuffix(config.Endpoint, "/responses") || config.Transport != nil || config.Shell != nil {
			return nil, errors.New("Responses requires a /responses endpoint and the read-only review tools")
		}
		bun, err = exec.LookPath("bun")
		if err != nil || !filepath.IsAbs(bun) {
			return nil, errors.New("OpenAI Responses requires Bun on PATH (use an absolute PATH entry)")
		}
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
	profile := engine.Profile{
		Adapter:             config.Protocol + "-v1",
		Endpoint:            config.Endpoint,
		Model:               config.Model,
		Tools:               strings.Join(names, ", "),
		MaxRequests:         config.MaxRequests,
		MaxToolCalls:        config.MaxToolCalls,
		MaxCompletionTokens: config.MaxCompletionTokens,
		TimeoutSeconds:      int(config.Timeout / time.Second),
	}
	data, _ := json.Marshal(struct {
		Profile                                               engine.Profile
		System, Closing, Reminder                             string
		Tools                                                 []tools.Definition
		RequestBytes, ResponseBytes, ReceivedBytes, DiffBytes int
	}{profile, system(config.Shell != nil), closing, reminder, definitions, maxRequestBytes, maxResponseBytes, maxReceivedBytes, maxDiffBytes})
	if config.Protocol == Responses {
		data = append(data, workerSource...)
	}
	hash := sha256.Sum256(data)
	profile.Digest = hex.EncodeToString(hash[:])
	transport := config.Transport
	if transport == nil {
		transport = &http.Transport{
			DialContext:            (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:    15 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxIdleConnsPerHost:    1,
			DisableCompression:     true,
			MaxResponseHeaderBytes: 64 << 10,
		}
	}
	httpClient := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{config: config, profile: profile, bun: bun, http: httpClient}, nil
}

// Close releases idle provider connections; it does not cancel an active Run.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Profile returns credential-free effective execution identity for durable jobs.
func (c *Client) Profile() engine.Profile { return c.profile }
