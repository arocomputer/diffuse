// Package config reads and edits the operator's execution profiles.
// Profiles live in ~/.diffuse/config.toml. Repository files never write or
// override them, and provider keys are referenced by environment variable name.
package config

import (
	"bytes"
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
type Profile struct {
	Kind                string `toml:"kind,omitempty"`
	Endpoint            string `toml:"endpoint,omitempty"`
	Model               string `toml:"model,omitempty"`
	APIKeyEnv           string `toml:"api_key_env,omitempty"`
	Timeout             string `toml:"timeout,omitempty"`
	MaxRequests         int    `toml:"max_requests,omitempty"`
	MaxToolCalls        int    `toml:"max_tool_calls,omitempty"`
	MaxCompletionTokens int    `toml:"max_completion_tokens,omitempty"`
}

// File is the whole configuration document.
type File struct {
	DefaultProfile string             `toml:"default_profile,omitempty"`
	Profiles       map[string]Profile `toml:"profile,omitempty"`
}

// DefaultAPIKeyEnv is read when a profile names no key variable.
const DefaultAPIKeyEnv = "DIFFUSE_API_KEY"

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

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
		if profile.Kind != "" && profile.Kind != "api" {
			return fmt.Errorf("profile %s: unsupported kind %q", name, profile.Kind)
		}
		if strings.ContainsAny(profile.APIKeyEnv, "=\x00") {
			return fmt.Errorf("profile %s: invalid api_key_env", name)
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
	profile.Endpoint = first(o.Endpoint, getenv("DIFFUSE_ENDPOINT"), profile.Endpoint)
	profile.Model = first(o.Model, getenv("DIFFUSE_MODEL"), profile.Model)
	profile.APIKeyEnv = first(o.APIKeyEnv, profile.APIKeyEnv, DefaultAPIKeyEnv)
	profile.Timeout = first(o.Timeout, profile.Timeout)
	if o.MaxRequests != 0 {
		profile.MaxRequests = o.MaxRequests
	}
	if o.MaxToolCalls != 0 {
		profile.MaxToolCalls = o.MaxToolCalls
	}
	if o.MaxCompletionTokens != 0 {
		profile.MaxCompletionTokens = o.MaxCompletionTokens
	}
	if profile.Endpoint == "" || profile.Model == "" {
		return "", Profile{}, errors.New("no review profile is configured; run 'diffuse init'")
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
		f.DefaultProfile = value
		return f.validate()
	}
	name, field, err := splitKey(key)
	if err != nil {
		return err
	}
	profile := f.Profiles[name]
	if err := field.set(&profile, value); err != nil {
		return err
	}
	if f.Profiles == nil {
		f.Profiles = make(map[string]Profile)
	}
	f.Profiles[name] = profile
	return f.validate()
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
