// Package harness runs a model review over a frozen change through bounded tools.
package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	subscription        bool
	Protocol            string // Defaults to Chat.
	Endpoint            string
	Model               string
	APIKey              string
	MaxRequests         int
	MaxToolCalls        int
	MaxCompletionTokens int
	Timeout             time.Duration
}

// Client uses one configured endpoint without provider fallback.
type Client struct {
	config  Config
	profile engine.Profile
	bun     string
	show    func(Activity)
}

// Open checks the configured provider and credentials before capture.
func Open() (*Client, error) {
	settings, err := config.Current()
	if err != nil {
		return nil, err
	}
	key, source, err := settings.Credential()
	if err != nil {
		return nil, err
	}
	if key == "" && settings.NeedsKey() {
		return nil, errors.New(source)
	}
	return FromSettings(settings, key)
}

// FromSettings validates resolved provider settings without contacting the endpoint.
func FromSettings(settings config.Settings, key string) (*Client, error) {
	cfg := Config{subscription: settings.Provider == config.ChatGPT, Protocol: settings.Protocol, Endpoint: settings.Endpoint, Model: settings.Model, APIKey: key}
	if cfg.subscription {
		plan, _ := config.Find(config.ChatGPT)
		if settings.Endpoint != plan.Endpoint || settings.Protocol != Responses || settings.APIKeyEnv != "" {
			return nil, errors.New("invalid ChatGPT configuration")
		}
	}
	if settings.Timeout != "" {
		timeout, err := time.ParseDuration(settings.Timeout)
		if err != nil || timeout <= 0 {
			return nil, errors.New("timeout must be a positive duration like 5m")
		}
		cfg.Timeout = timeout
	}
	return New(cfg)
}

// New validates the endpoint, execution limits and Bun executable before capture.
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
	// Flash shares its output budget between reasoning and tool calls.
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
	bun, err := bunPath()
	if err != nil {
		return nil, err
	}
	definitions := tools.Definitions(true, false)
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
	if cfg.subscription {
		profile.Adapter = "chatgpt-v1"
		profile.MaxCompletionTokens = 0
	}
	data, _ := json.Marshal(struct {
		Profile                                               engine.Profile
		System, Closing, Reminder                             string
		Tools, BrowserTools                                   []tools.Definition
		Verification, VerificationClosing                     string
		RequestBytes, ResponseBytes, ReceivedBytes, DiffBytes int
	}{profile, system(), closing, reminder, definitions, tools.Definitions(true, true), verificationPrompt, verificationClosing, maxRequestBytes, maxResponseBytes, maxReceivedBytes, maxDiffBytes})
	hash := sha256.Sum256(append(data, workerSource...))
	profile.Digest = hex.EncodeToString(hash[:])
	return &Client{config: cfg, profile: profile, bun: bun}, nil
}

// Profile identifies the effective review settings without credentials.
func (c *Client) Profile() engine.Profile { return c.profile }

func bunPath() (string, error) {
	bun, err := exec.LookPath("bun")
	if err != nil || !filepath.IsAbs(bun) {
		return "", errors.New("provider reviews require Bun on PATH (use an absolute PATH entry)")
	}
	return bun, nil
}
