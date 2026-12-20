// Package config resolves operator-owned provider settings from ~/.diffuse/config.json. Provider keys live separately.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/arocomputer/diffuse/src/store/home"
)

// Settings selects the operator's default reviewer. APIKeyEnv holds a variable name.
type Settings struct {
	Schema       string                `toml:"-"`
	Repositories map[string]Repository `toml:"-"`
	CodeMode     bool                  `toml:"-"`
	Provider     string                `toml:"provider,omitempty"`
	Models       []string              `toml:"models,omitempty"`
	Model        string                `toml:"model,omitempty"`
	Endpoint     string                `toml:"endpoint,omitempty"`
	APIKeyEnv    string                `toml:"api_key_env,omitempty"`
	Timeout      string                `toml:"timeout,omitempty"`
	ReviewModels ReviewModels          `toml:"review_models,omitempty"`
	// Protocol comes from the provider table and cannot be set in the file.
	Protocol string `toml:"-"`
}

// ErrNotConfigured means no reviewer has been chosen yet; `diffuse setup` fixes it.
var ErrNotConfigured = errors.New("no reviewer is set up yet; run 'diffuse setup'")

// DefaultAPIKeyEnv applies when neither the preset nor the operator names a key variable.
const DefaultAPIKeyEnv = "DIFFUSE_API_KEY"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func Path() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// loadTOML is only used while upgrading an existing installation.
func loadTOML(name string, data []byte) (Settings, error) {
	var file struct {
		Settings
		Kind string `toml:"kind"` // Older built-in configs used kind = "diffuse".
	}
	meta, err := toml.Decode(string(data), &file)
	s := file.Settings
	if err != nil {
		return Settings{}, fmt.Errorf("%s: invalid TOML settings", name)
	}
	for _, key := range meta.Undecoded() {
		if top := key[0]; top == "default_profile" || top == "profile" {
			return Settings{}, fmt.Errorf("%s uses the old profile format; run 'diffuse setup' to replace it", name)
		}
	}
	if file.Kind != "" && file.Kind != "diffuse" {
		return Settings{}, fmt.Errorf("%s uses the old kind %q; run 'diffuse setup' to replace it", name, file.Kind)
	}
	for _, key := range meta.Undecoded() {
		if key[0] == "verify" {
			return Settings{}, fmt.Errorf("%s: remove the verify setting and use diffuse review --verify instead", name)
		}
		if !retired[key[0]] {
			return Settings{}, fmt.Errorf("%s: unknown setting %s", name, key[0])
		}
	}
	if err := s.validate(); err != nil {
		return Settings{}, fmt.Errorf("%s: %v", name, err)
	}
	return s, nil
}

// Older configs may contain these limits. Only timeout remains configurable.
var retired = map[string]bool{"max_requests": true, "max_tool_calls": true, "max_completion_tokens": true}

func (s Settings) validate() error {
	if s.Provider == "" {
		return ErrNotConfigured
	}
	if _, ok := Find(s.Provider); !ok && s.Provider != Custom {
		return fmt.Errorf("unknown provider %q", s.Provider)
	}
	if s.Provider == Custom {
		if err := ValidateEndpoint(s.Endpoint); err != nil {
			return err
		}
	}
	if s.Provider != Custom && s.Endpoint != "" {
		return fmt.Errorf("an endpoint applies only to provider custom")
	}
	seen := map[string]bool{}
	for _, id := range s.Models {
		if !HostedModelID(id) || seen[id] {
			return errors.New("favorites must contain distinct hosted provider/model identifiers")
		}
		seen[id] = true
	}
	if s.Provider == ChatGPT && s.APIKeyEnv != "" {
		return errors.New("ChatGPT uses diffuse login chatgpt and cannot take an API key")
	}
	if s.Provider == Claude && s.APIKeyEnv != "" {
		return errors.New("The Claude provider uses your Claude Code sign-in and cannot take an API key")
	}
	if s.APIKeyEnv != "" && !envName.MatchString(s.APIKeyEnv) {
		return errors.New("invalid apiKeyEnv")
	}
	if err := s.validateContext(); err != nil {
		return err
	}
	return s.ReviewModels.validate(s)
}

// ValidateEndpoint rejects embedded credentials before preview, persistence or execution.
func ValidateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(endpoint, "#\\") || u.Opaque != "" {
		return errors.New("endpoint must be an absolute URL without credentials, query or fragment")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback()) {
		return errors.New("endpoint requires HTTPS or literal loopback HTTP")
	}
	return nil
}

func Current() (Settings, error) {
	path, err := Path()
	if err != nil {
		return Settings{}, err
	}
	settings, err := Load(path)
	if err != nil {
		return Settings{}, err
	}
	return settings.Resolve()
}

// NeedsKey permits anonymous access only to a loopback provider. Claude
// Code signs in by itself.
func (s Settings) NeedsKey() bool {
	if s.Provider == Claude {
		return false
	}
	u, err := url.Parse(s.Endpoint)
	return err != nil || !net.ParseIP(u.Hostname()).IsLoopback()
}

func (s Settings) Resolve() (Settings, error) {
	if err := s.validate(); err != nil {
		return s, err
	}
	s.Protocol = "chat"
	if preset, ok := Find(s.Provider); ok {
		s.Protocol, s.Endpoint = preset.Protocol, preset.Endpoint
		s.APIKeyEnv = cmp.Or(s.APIKeyEnv, preset.KeyEnv)
		s.Model = cmp.Or(s.Model, preset.Model)
	}
	if s.Provider != ChatGPT && s.Provider != Claude {
		s.APIKeyEnv = cmp.Or(s.APIKeyEnv, DefaultAPIKeyEnv)
	}
	if s.Provider == ChatGPT && s.Model == "" {
		return s, errors.New("run diffuse login chatgpt to select a model from your plan")
	}
	if s.Model == "" {
		return s, fmt.Errorf("provider %s has no default model; set one in the config or pass --model to 'diffuse setup'", s.Provider)
	}
	return s, nil
}
