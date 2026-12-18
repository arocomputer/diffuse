// Package harness reviews a captured change through a bounded tool session.
// Only findings accepted by the session enter the report.
package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness/tools"
	"github.com/arocomputer/diffuse/src/store/config"
)

const (
	Chat      = "chat"
	Messages  = "messages"
	Responses = "responses"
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
}

// Client is a single explicitly selected endpoint; there are no retries/fallbacks.
type Client struct {
	config  Config
	profile engine.Profile
	bun     string
}

// Open checks credentials before capture. CLI reviews and evaluations share this path.
func Open() (*Client, error) {
	settings, err := config.Current()
	if err != nil {
		return nil, err
	}
	key := os.Getenv(settings.APIKeyEnv)
	if key == "" && settings.NeedsKey() {
		return nil, fmt.Errorf("%s is not set; export your %s key", settings.APIKeyEnv, settings.Provider)
	}
	return FromSettings(settings, key)
}

// FromSettings validates resolved provider settings without contacting the endpoint.
func FromSettings(settings config.Settings, key string) (*Client, error) {
	cfg := Config{Protocol: settings.Protocol, Endpoint: settings.Endpoint, Model: settings.Model, APIKey: key}
	if settings.Timeout != "" {
		timeout, err := time.ParseDuration(settings.Timeout)
		if err != nil || timeout <= 0 {
			return nil, errors.New("timeout must be a positive duration like 5m")
		}
		cfg.Timeout = timeout
	}
	return New(cfg)
}

// New validates configuration before source capture or provider disclosure.
// HTTPS is required except for literal loopback HTTP; redirects and proxies are disabled.
// The provider worker requires an absolute Bun executable on the operator PATH.
func New(cfg Config) (*Client, error) {
	if err := config.ValidateEndpoint(cfg.Endpoint); err != nil {
		return nil, err
	}
	switch cfg.Protocol {
	case "":
		cfg.Protocol = Chat
	case Chat, Messages:
	case Responses:
		if !strings.HasSuffix(cfg.Endpoint, "/responses") {
			return nil, errors.New("Responses requires a /responses endpoint")
		}
	default:
		return nil, fmt.Errorf("unsupported protocol %q", cfg.Protocol)
	}
	if cfg.Model == "" || len(cfg.Model) > 200 || strings.IndexFunc(cfg.Model, unicode.IsSpace) >= 0 || strings.IndexFunc(cfg.Model, unicode.IsControl) >= 0 {
		return nil, fmt.Errorf("model must be an explicit nonempty identifier")
	}
	if strings.ContainsAny(cfg.APIKey, "\r\n") || len(cfg.APIKey) > 8192 {
		return nil, fmt.Errorf("invalid API credential")
	}
	if cfg.MaxRequests == 0 {
		cfg.MaxRequests = 48
	}
	if cfg.MaxToolCalls == 0 {
		cfg.MaxToolCalls = 256
	}
	// Flash shares its output limit between reasoning and tool calls. Live
	// reviews exhausted 4096 tokens even at low effort.
	preset, _ := config.Find("opencode-go")
	effort := ""
	if cfg.Protocol == Chat && cfg.Endpoint == preset.Endpoint && cfg.Model == "deepseek-v4.1-flash" {
		effort = "low"
		if cfg.MaxCompletionTokens == 0 {
			cfg.MaxCompletionTokens = 8192
		}
	}
	if cfg.MaxCompletionTokens == 0 {
		cfg.MaxCompletionTokens = 4096
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Minute
	}
	if cfg.MaxRequests < 1 || cfg.MaxRequests > 64 || cfg.MaxToolCalls < 1 || cfg.MaxToolCalls > 512 || cfg.MaxCompletionTokens < 1 || cfg.MaxCompletionTokens > 16384 || cfg.Timeout < time.Second || cfg.Timeout > time.Hour || cfg.Timeout%time.Second != 0 {
		return nil, fmt.Errorf("execution limits are outside supported bounds")
	}
	bun, err := exec.LookPath("bun")
	if err != nil || !filepath.IsAbs(bun) {
		return nil, errors.New("provider reviews require Bun on PATH (use an absolute PATH entry)")
	}
	definitions := tools.Definitions(true)
	names := make([]string, 0, len(definitions))
	for _, tool := range definitions {
		names = append(names, tool.Name)
	}
	profile := engine.Profile{
		ReasoningEffort:     effort,
		Adapter:             cfg.Protocol + "-v1",
		Endpoint:            cfg.Endpoint,
		Model:               cfg.Model,
		Tools:               strings.Join(names, ", "),
		MaxRequests:         cfg.MaxRequests,
		MaxToolCalls:        cfg.MaxToolCalls,
		MaxCompletionTokens: cfg.MaxCompletionTokens,
		TimeoutSeconds:      int(cfg.Timeout / time.Second),
	}
	data, _ := json.Marshal(struct {
		Profile                                               engine.Profile
		System, Closing, Reminder                             string
		Tools                                                 []tools.Definition
		RequestBytes, ResponseBytes, ReceivedBytes, DiffBytes int
	}{profile, system(), closing, reminder, definitions, maxRequestBytes, maxResponseBytes, maxReceivedBytes, maxDiffBytes})
	hash := sha256.Sum256(append(data, workerSource...))
	profile.Digest = hex.EncodeToString(hash[:])
	return &Client{config: cfg, profile: profile, bun: bun}, nil
}

// Profile returns credential-free effective execution identity for durable jobs.
func (c *Client) Profile() engine.Profile { return c.profile }
