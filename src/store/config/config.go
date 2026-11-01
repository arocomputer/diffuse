// Package config reads and writes the operator's reviewer settings, one flat file at
// ~/.diffuse/config.toml, and holds the provider table the diffuse reviewer chooses
// from (providers.go and the generated table.go). Repository files never write or
// override the config, and provider keys are referenced by environment variable name,
// never stored.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/arocomputer/diffuse/src/store/home"
)

// Settings say how a review runs. Kind "diffuse" is the built-in reviewer: it calls the
// model provider named by Provider (a preset from the provider table, or "custom" with
// its own Chat Completions Endpoint) with the key in the environment variable APIKeyEnv.
// "claude" and "codex" run Diffuse's own copy of that agent. Zero budget fields mean
// "use the default". Verify makes every review re-check its findings with a second
// pass of the same reviewer (`diffuse review --verify` does it for one run).
type Settings struct {
	Kind                string   `toml:"kind,omitempty"`
	Provider            string   `toml:"provider,omitempty"`
	Model               string   `toml:"model,omitempty"`
	Endpoint            string   `toml:"endpoint,omitempty"`
	APIKeyEnv           string   `toml:"api_key_env,omitempty"`
	Executable          string   `toml:"executable,omitempty"`
	PassEnv             []string `toml:"pass_env,omitempty"`
	Sandbox             string   `toml:"sandbox,omitempty"`
	Timeout             string   `toml:"timeout,omitempty"`
	MaxRequests         int      `toml:"max_requests,omitzero"`
	MaxToolCalls        int      `toml:"max_tool_calls,omitzero"`
	MaxCompletionTokens int      `toml:"max_completion_tokens,omitzero"`
	Verify              bool     `toml:"verify,omitempty"`
	// Protocol is the provider's wire format ("chat" or "messages"), filled by Resolve
	// from the provider table; it is never a file key.
	Protocol string `toml:"-"`
}

// ErrNotConfigured means no reviewer has been chosen yet; `diffuse setup` fixes it.
var ErrNotConfigured = errors.New("no reviewer is set up yet; run 'diffuse setup'")

// DefaultAPIKeyEnv is read when the provider has no key variable of its own and the
// config names none.
const DefaultAPIKeyEnv = "DIFFUSE_API_KEY"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Path returns the configuration file location.
func Path() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// Load reads the file; a missing file is empty settings. Unknown keys are errors, so a
// typo cannot silently change how a review runs, and a file in an old format says so.
func Load(name string) (Settings, error) {
	data, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	meta, err := toml.Decode(string(data), &s)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %v", name, err)
	}
	for _, key := range meta.Undecoded() {
		if top := key[0]; top == "default_profile" || top == "profile" {
			return Settings{}, fmt.Errorf("%s uses the old profile format; run 'diffuse setup' to replace it", name)
		}
	}
	if s.Kind == "api" || s.Kind == "anthropic" {
		return Settings{}, fmt.Errorf("%s uses the old kind %q; run 'diffuse setup' to replace it", name, s.Kind)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return Settings{}, fmt.Errorf("%s: unknown setting %s", name, unknown[0])
	}
	if err := s.validate(); err != nil {
		return Settings{}, fmt.Errorf("%s: %v", name, err)
	}
	return s, nil
}

// Save atomically writes the settings with private permissions.
func Save(name string, s Settings) error {
	if err := s.validate(); err != nil {
		return err
	}
	var buffer bytes.Buffer
	if err := toml.NewEncoder(&buffer).Encode(s); err != nil {
		return err
	}
	return home.WriteFile(name, buffer.Bytes())
}

// validate checks the keys against the kind: diffuse needs a known provider, an endpoint
// goes only with the custom provider, the request and token budgets go only with
// diffuse, and the agent keys go only with an agent.
func (s Settings) validate() error {
	switch s.Kind {
	case "":
	case "diffuse":
		if _, ok := Find(s.Provider); !ok && s.Provider != Custom {
			if s.Provider == "" {
				return errors.New("kind diffuse needs a provider")
			}
			return fmt.Errorf("unknown provider %q", s.Provider)
		}
		if s.Provider == Custom && s.Endpoint == "" {
			return errors.New("provider custom needs an endpoint")
		}
		if s.Provider != Custom && s.Endpoint != "" {
			return fmt.Errorf("an endpoint applies to provider custom, not %s", s.Provider)
		}
		if s.Executable != "" || s.Sandbox != "" || len(s.PassEnv) != 0 {
			return errors.New("executable, sandbox and pass_env apply to claude and codex, not diffuse")
		}
	case "claude", "codex":
		if s.Provider != "" || s.Endpoint != "" || s.APIKeyEnv != "" {
			return fmt.Errorf("provider, endpoint and api_key_env apply to kind diffuse, not %s", s.Kind)
		}
		if s.MaxRequests != 0 || s.MaxToolCalls != 0 || s.MaxCompletionTokens != 0 {
			return fmt.Errorf("max_requests, max_tool_calls and max_completion_tokens apply to kind diffuse, not %s", s.Kind)
		}
	default:
		return fmt.Errorf("unsupported kind %q", s.Kind)
	}
	if strings.ContainsAny(s.APIKeyEnv, "=\x00") {
		return errors.New("invalid api_key_env")
	}
	if s.Sandbox != "" && s.Sandbox != "none" && s.Sandbox != "bwrap" {
		return errors.New(`sandbox must be "bwrap" or "none"`)
	}
	for _, variable := range s.PassEnv {
		if !envName.MatchString(variable) {
			return fmt.Errorf("invalid pass_env name %q", variable)
		}
	}
	return nil
}

// Resolve validates the settings and, for the diffuse reviewer, fills in the provider's
// protocol, endpoint, key variable and default model from the provider table. A provider
// with no default model (a local server, or custom) needs one in the config. It returns
// ErrNotConfigured when no reviewer is chosen.
func (s Settings) Resolve() (Settings, error) {
	if s.Kind == "" {
		return s, ErrNotConfigured
	}
	if err := s.validate(); err != nil {
		return s, err
	}
	if s.Kind != "diffuse" {
		return s, nil
	}
	s.Protocol = "chat"
	if preset, ok := Find(s.Provider); ok {
		s.Protocol, s.Endpoint = preset.Protocol, preset.Endpoint
		s.APIKeyEnv = first(s.APIKeyEnv, preset.KeyEnv)
		s.Model = first(s.Model, preset.Model)
	}
	s.APIKeyEnv = first(s.APIKeyEnv, DefaultAPIKeyEnv)
	if s.Model == "" {
		return s, fmt.Errorf("provider %s has no default model; set one in the config or pass --model to 'diffuse setup'", s.Provider)
	}
	return s, nil
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
