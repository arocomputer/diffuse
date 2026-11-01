// Package config reads and writes the operator's reviewer settings, one flat file at
// ~/.diffuse/config.toml. Repository files never write or override it, and provider keys
// are referenced by environment variable name, never stored.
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

	"github.com/arocomputer/diffuse/src/home"
)

// Settings say how a review runs. Kind "api" calls an OpenAI-style Chat Completions
// endpoint (which almost every provider offers); "anthropic" calls Anthropic's Messages
// API with your key; "claude" and "codex" run Diffuse's own copy of that agent. Zero
// budget fields mean "use the default".
type Settings struct {
	Kind                string   `toml:"kind,omitempty"`
	Model               string   `toml:"model,omitempty"`
	Endpoint            string   `toml:"endpoint,omitempty"`
	APIKeyEnv           string   `toml:"api_key_env,omitempty"`
	Executable          string   `toml:"executable,omitempty"`
	PassEnv             []string `toml:"pass_env,omitempty"`
	Sandbox             string   `toml:"sandbox,omitempty"`
	Timeout             string   `toml:"timeout,omitempty"`
	MaxRequests         int      `toml:"max_requests,omitempty"`
	MaxToolCalls        int      `toml:"max_tool_calls,omitempty"`
	MaxCompletionTokens int      `toml:"max_completion_tokens,omitempty"`
}

// ErrNotConfigured means no reviewer has been chosen yet; `diffuse setup` fixes it.
var ErrNotConfigured = errors.New("no reviewer is set up yet; run 'diffuse setup'")

// DefaultAPIKeyEnv is read when an api reviewer names no key variable.
const DefaultAPIKeyEnv = "DIFFUSE_API_KEY"

// hosted describes the providers whose public endpoint and key variable are fixed by
// the provider itself, so the settings only need a model.
var hosted = map[string]struct{ endpoint, keyEnv string }{
	"anthropic": {"https://api.anthropic.com/v1/messages", "ANTHROPIC_API_KEY"},
}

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
// typo cannot silently change how a review runs.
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

func (s Settings) validate() error {
	switch s.Kind {
	case "", "api", "anthropic", "claude", "codex":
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

// Resolve fills in the hosted providers' endpoint and key variable and checks that what
// the kind needs is present. It returns ErrNotConfigured when no reviewer is chosen.
func (s Settings) Resolve() (Settings, error) {
	if s.Kind == "" {
		return s, ErrNotConfigured
	}
	provider := hosted[s.Kind]
	s.Endpoint = first(s.Endpoint, provider.endpoint)
	s.APIKeyEnv = first(s.APIKeyEnv, provider.keyEnv, DefaultAPIKeyEnv)
	switch s.Kind {
	case "api":
		if s.Endpoint == "" || s.Model == "" {
			return s, errors.New("the config needs an endpoint and a model; run 'diffuse setup'")
		}
	case "anthropic":
		if s.Model == "" {
			return s, errors.New("the config needs a model; run 'diffuse setup'")
		}
	case "claude", "codex":
		if s.Endpoint != "" {
			return s, fmt.Errorf("an endpoint applies to API reviewers, not %s", s.Kind)
		}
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
