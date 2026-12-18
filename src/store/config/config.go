// Package config reads and writes the operator's reviewer settings, one flat file at
// ~/.diffuse/config.toml, and holds the provider table the diffuse reviewer chooses
// from (providers.go and the generated table.go). Repository files never write or
// override the config, and keys stay outside config.toml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/arocomputer/diffuse/src/store/home"
)

// Settings selects one provider. APIKeyEnv names a variable and never holds the key.
type Settings struct {
	Provider  string   `toml:"provider,omitempty"`
	Models    []string `toml:"models,omitempty"`
	Model     string   `toml:"model,omitempty"`
	Endpoint  string   `toml:"endpoint,omitempty"`
	APIKeyEnv string   `toml:"api_key_env,omitempty"`
	Timeout   string   `toml:"timeout,omitempty"`
	// Protocol is the provider's wire format ("chat", "responses" or "messages"), filled by Resolve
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
	var file struct {
		Settings
		Kind string `toml:"kind"` // Older built-in configs used kind = "diffuse".
	}
	meta, err := toml.Decode(string(data), &file)
	s := file.Settings
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %v", name, err)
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
			return Settings{}, fmt.Errorf("%s: reviews now run once; remove the verify setting", name)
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

// retired names settings that earlier versions wrote and this one ignores: the three
// request, tool-call and token budgets, replaced by timeout as the one bound. A config
// that has them still loads, so an upgrade never needs a hand edit.
var retired = map[string]bool{"max_requests": true, "max_tool_calls": true, "max_completion_tokens": true}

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

// validate keeps endpoint overrides exclusive to custom providers.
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
			return errors.New("models must contain distinct hosted provider/model identifiers")
		}
		seen[id] = true
	}
	if s.APIKeyEnv != "" && !envName.MatchString(s.APIKeyEnv) {
		return errors.New("invalid api_key_env")
	}
	return nil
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

// Current resolves the operator's provider without touching the checkout.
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

// NeedsKey permits anonymous access only to a loopback provider.
func (s Settings) NeedsKey() bool {
	u, err := url.Parse(s.Endpoint)
	return err != nil || !net.ParseIP(u.Hostname()).IsLoopback()
}

// Resolve fills provider defaults before the first request.
func (s Settings) Resolve() (Settings, error) {
	if err := s.validate(); err != nil {
		return s, err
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
