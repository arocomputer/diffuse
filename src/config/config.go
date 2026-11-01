// Package config reads and edits the operator's execution profiles.
// Profiles live in ~/.diffuse/config.toml. Repository files never write or
// override them, and provider keys are referenced by environment variable name.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/arocomputer/diffuse/src/home"
)

// Profile selects how a review executes. Zero budget fields mean "use the default".
// Kind "api" calls a Chat Completions endpoint; "anthropic" and "openai" call those
// providers' Messages and Responses APIs with your key; "claude", "codex" and
// "command" run an external agent that signs in with its own login or key.
type Profile struct {
	Kind                string   `toml:"kind,omitempty"`
	Endpoint            string   `toml:"endpoint,omitempty"`
	Model               string   `toml:"model,omitempty"`
	APIKeyEnv           string   `toml:"api_key_env,omitempty"`
	Executable          string   `toml:"executable,omitempty"`
	Command             []string `toml:"command,omitempty"`
	PassEnv             []string `toml:"pass_env,omitempty"`
	Sandbox             string   `toml:"sandbox,omitempty"`
	Verify              bool     `toml:"verify,omitempty"`
	Timeout             string   `toml:"timeout,omitempty"`
	MaxRequests         int      `toml:"max_requests,omitempty"`
	MaxToolCalls        int      `toml:"max_tool_calls,omitempty"`
	MaxCompletionTokens int      `toml:"max_completion_tokens,omitempty"`
}

// File is the whole configuration document.
type File struct {
	DefaultProfile string             `toml:"default_profile,omitempty"`
	Profiles       map[string]Profile `toml:"profile,omitempty"`
}

// DefaultAPIKeyEnv is read when a generic api profile names no key variable.
const DefaultAPIKeyEnv = "DIFFUSE_API_KEY"

// hosted describes the providers whose public endpoint and key variable are fixed by
// the provider itself, so a profile only needs a model.
var hosted = map[string]struct{ endpoint, keyEnv string }{
	"anthropic": {"https://api.anthropic.com/v1/messages", "ANTHROPIC_API_KEY"},
	"openai":    {"https://api.openai.com/v1/responses", "OPENAI_API_KEY"},
}

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Path returns the configuration file location.
func Path() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// Load reads the file; a missing file is an empty configuration, and unknown keys
// are errors so a typo cannot silently change how a review runs.
func Load(name string) (File, error) {
	data, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, err
	}
	var file File
	meta, err := toml.Decode(string(data), &file)
	if err != nil {
		return File{}, fmt.Errorf("%s: %v", name, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return File{}, fmt.Errorf("%s: unknown setting %s", name, unknown[0])
	}
	if err := file.validate(); err != nil {
		return File{}, fmt.Errorf("%s: %v", name, err)
	}
	return file, nil
}

// Save atomically writes the configuration with private permissions.
func Save(name string, file File) error {
	if err := file.validate(); err != nil {
		return err
	}
	var buffer bytes.Buffer
	if err := toml.NewEncoder(&buffer).Encode(file); err != nil {
		return err
	}
	return home.WriteFile(name, buffer.Bytes())
}

func (f File) validate() error {
	for name, profile := range f.Profiles {
		if !profileName.MatchString(name) {
			return fmt.Errorf("profile name %q must be 1-32 lowercase letters, digits, '-' or '_'", name)
		}
		switch profile.Kind {
		case "", "api", "anthropic", "openai", "claude", "codex", "command":
		default:
			return fmt.Errorf("profile %s: unsupported kind %q", name, profile.Kind)
		}
		if strings.ContainsAny(profile.APIKeyEnv, "=\x00") {
			return fmt.Errorf("profile %s: invalid api_key_env", name)
		}
		if profile.Sandbox != "" && profile.Sandbox != "none" && profile.Sandbox != "bwrap" {
			return fmt.Errorf("profile %s: sandbox must be \"bwrap\" or \"none\"", name)
		}
		for _, variable := range profile.PassEnv {
			if !envName.MatchString(variable) {
				return fmt.Errorf("profile %s: invalid pass_env name %q", name, variable)
			}
		}
	}
	if f.DefaultProfile != "" {
		if _, ok := f.Profiles[f.DefaultProfile]; !ok {
			return fmt.Errorf("default_profile %q does not exist", f.DefaultProfile)
		}
	}
	return nil
}

// Overrides carry command-line values; the zero value of a field means "unset".
type Overrides struct {
	Profile, Endpoint, Model, APIKeyEnv, Timeout   string
	MaxRequests, MaxToolCalls, MaxCompletionTokens int
	Verify                                         bool
}

// Resolve picks the profile and applies overrides. Precedence, highest first: flag,
// DIFFUSE_* environment variable, profile, default. Flags may supply a whole
// profile when no file exists.
func (f File) Resolve(getenv func(string) string, o Overrides) (string, Profile, error) {
	name := first(o.Profile, getenv("DIFFUSE_PROFILE"), f.DefaultProfile)
	var profile Profile
	if name != "" {
		var ok bool
		if profile, ok = f.Profiles[name]; !ok {
			return "", Profile{}, fmt.Errorf("profile %q does not exist; see 'diffuse settings list'", name)
		}
	}
	profile.Kind = first(profile.Kind, "api")
	provider := hosted[profile.Kind]
	profile.Endpoint = first(o.Endpoint, getenv("DIFFUSE_ENDPOINT"), profile.Endpoint, provider.endpoint)
	profile.Model = first(o.Model, getenv("DIFFUSE_MODEL"), profile.Model)
	profile.APIKeyEnv = first(o.APIKeyEnv, profile.APIKeyEnv, provider.keyEnv, DefaultAPIKeyEnv)
	profile.Timeout = first(o.Timeout, profile.Timeout)
	profile.Verify = profile.Verify || o.Verify
	if o.MaxRequests != 0 {
		profile.MaxRequests = o.MaxRequests
	}
	if o.MaxToolCalls != 0 {
		profile.MaxToolCalls = o.MaxToolCalls
	}
	if o.MaxCompletionTokens != 0 {
		profile.MaxCompletionTokens = o.MaxCompletionTokens
	}
	switch profile.Kind {
	case "api":
		if profile.Endpoint == "" || profile.Model == "" {
			return "", Profile{}, errors.New("no review profile is configured; run 'diffuse init'")
		}
	case "anthropic", "openai":
		if profile.Model == "" {
			return "", Profile{}, fmt.Errorf("a %s profile needs a model; see 'diffuse settings set profile.NAME.model'", profile.Kind)
		}
	case "claude", "codex":
		if profile.Endpoint != "" {
			return "", Profile{}, fmt.Errorf("--endpoint and DIFFUSE_ENDPOINT apply to api profiles, not %s", profile.Kind)
		}
	case "command":
		if len(profile.Command) == 0 {
			return "", Profile{}, errors.New("a command profile needs a command; see 'diffuse settings set profile.NAME.command'")
		}
	}
	return name, profile, nil
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// Keys lists every settable key in the configuration, sorted, as "key = value".
func (f File) Keys() []string {
	var lines []string
	if f.DefaultProfile != "" {
		lines = append(lines, "default_profile = "+f.DefaultProfile)
	}
	for name, profile := range f.Profiles {
		for _, field := range profileFields {
			if value := field.get(profile); value != "" {
				lines = append(lines, "profile."+name+"."+field.name+" = "+value)
			}
		}
	}
	sort.Strings(lines)
	return lines
}

// Get returns one setting; ok is false when it is unset.
func (f File) Get(key string) (string, bool, error) {
	if key == "default_profile" {
		return f.DefaultProfile, f.DefaultProfile != "", nil
	}
	name, field, err := splitKey(key)
	if err != nil {
		return "", false, err
	}
	value := field.get(f.Profiles[name])
	return value, value != "", nil
}

// Set assigns one setting, creating the profile on first use.
func (f *File) Set(key, value string) error {
	if key == "default_profile" {
		previous := f.DefaultProfile
		f.DefaultProfile = value
		if err := f.validate(); err != nil {
			f.DefaultProfile = previous
			return err
		}
		return nil
	}
	name, field, err := splitKey(key)
	if err != nil {
		return err
	}
	profile := f.Profiles[name]
	if err := field.set(&profile, value); err != nil {
		return err
	}
	previous, existed := f.Profiles[name]
	if f.Profiles == nil {
		f.Profiles = make(map[string]Profile)
	}
	f.Profiles[name] = profile
	if err := f.validate(); err != nil {
		if existed {
			f.Profiles[name] = previous
		} else {
			delete(f.Profiles, name)
		}
		return err
	}
	return nil
}

// Unset clears one setting. Clearing default_profile or a whole profile is allowed;
// clearing a profile's last field removes it only through "profile.NAME".
func (f *File) Unset(key string) error {
	if key == "default_profile" {
		f.DefaultProfile = ""
		return nil
	}
	if name, ok := strings.CutPrefix(key, "profile."); ok && !strings.Contains(name, ".") {
		if _, exists := f.Profiles[name]; !exists {
			return fmt.Errorf("profile %q does not exist", name)
		}
		if f.DefaultProfile == name {
			return fmt.Errorf("profile %q is the default; change default_profile first", name)
		}
		delete(f.Profiles, name)
		return nil
	}
	name, field, err := splitKey(key)
	if err != nil {
		return err
	}
	profile, exists := f.Profiles[name]
	if !exists {
		return fmt.Errorf("profile %q does not exist", name)
	}
	if err := field.set(&profile, ""); err != nil {
		return err
	}
	f.Profiles[name] = profile
	return nil
}

type field struct {
	name string
	get  func(Profile) string
	set  func(*Profile, string) error
}

func text(name string, pointer func(*Profile) *string) field {
	return field{name, func(p Profile) string { return *pointer(&p) }, func(p *Profile, v string) error {
		*pointer(p) = v
		return nil
	}}
}

// list is a string-list field. It is edited as a JSON array, or as comma-separated
// text unless jsonOnly (a command's arguments may contain spaces and commas).
func list(name string, jsonOnly bool, pointer func(*Profile) *[]string) field {
	return field{name, func(p Profile) string {
		values := *pointer(&p)
		if len(values) == 0 {
			return ""
		}
		data, _ := json.Marshal(values)
		return string(data)
	}, func(p *Profile, v string) error {
		var values []string
		switch {
		case v == "":
		case jsonOnly || strings.HasPrefix(v, "["):
			if err := json.Unmarshal([]byte(v), &values); err != nil {
				return fmt.Errorf("%s must be a JSON array of strings, e.g. [\"prog\",\"--flag\"]", name)
			}
		default:
			values = strings.Split(v, ",")
		}
		*pointer(p) = values
		return nil
	}}
}

func boolean(name string, pointer func(*Profile) *bool) field {
	return field{name, func(p Profile) string {
		if *pointer(&p) {
			return "true"
		}
		return ""
	}, func(p *Profile, v string) error {
		switch v {
		case "true":
			*pointer(p) = true
		case "false", "":
			*pointer(p) = false
		default:
			return fmt.Errorf("%s must be true or false", name)
		}
		return nil
	}}
}

func number(name string, pointer func(*Profile) *int) field {
	return field{name, func(p Profile) string {
		if n := *pointer(&p); n != 0 {
			return strconv.Itoa(n)
		}
		return ""
	}, func(p *Profile, v string) error {
		if v == "" {
			*pointer(p) = 0
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return fmt.Errorf("%s must be a positive integer", name)
		}
		*pointer(p) = n
		return nil
	}}
}

var profileFields = []field{
	text("kind", func(p *Profile) *string { return &p.Kind }),
	text("endpoint", func(p *Profile) *string { return &p.Endpoint }),
	text("model", func(p *Profile) *string { return &p.Model }),
	text("api_key_env", func(p *Profile) *string { return &p.APIKeyEnv }),
	text("executable", func(p *Profile) *string { return &p.Executable }),
	list("command", true, func(p *Profile) *[]string { return &p.Command }),
	list("pass_env", false, func(p *Profile) *[]string { return &p.PassEnv }),
	text("sandbox", func(p *Profile) *string { return &p.Sandbox }),
	boolean("verify", func(p *Profile) *bool { return &p.Verify }),
	text("timeout", func(p *Profile) *string { return &p.Timeout }),
	number("max_requests", func(p *Profile) *int { return &p.MaxRequests }),
	number("max_tool_calls", func(p *Profile) *int { return &p.MaxToolCalls }),
	number("max_completion_tokens", func(p *Profile) *int { return &p.MaxCompletionTokens }),
}

// splitKey parses "profile.NAME.FIELD".
func splitKey(key string) (string, field, error) {
	parts := strings.Split(key, ".")
	if len(parts) != 3 || parts[0] != "profile" || !profileName.MatchString(parts[1]) {
		return "", field{}, fmt.Errorf("unknown setting %q; use default_profile or profile.NAME.FIELD", key)
	}
	for _, f := range profileFields {
		if f.name == parts[2] {
			return parts[1], f, nil
		}
	}
	return "", field{}, fmt.Errorf("unknown profile field %q", parts[2])
}
