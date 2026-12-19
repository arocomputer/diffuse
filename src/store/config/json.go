package config

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/store/home"
)

// Repository authorizes one local tree for named review sources and models.
type Repository struct {
	Path         string   `json:"path"`
	Sources      []string `json:"sources"`
	Destinations []string `json:"destinations"`
}

type document struct {
	Schema    string       `json:"$schema,omitempty"`
	Provider  string       `json:"provider,omitempty"`
	Model     string       `json:"model,omitempty"`
	Favorites []string     `json:"favorites,omitempty"`
	Endpoint  string       `json:"endpoint,omitempty"`
	APIKeyEnv string       `json:"apiKeyEnv,omitempty"`
	Timeout   string       `json:"timeout,omitempty"`
	Review    ReviewModels `json:"review,omitempty"`
	Context   struct {
		Repositories map[string]Repository `json:"repositories,omitempty"`
	} `json:"context,omitempty"`
	Experimental struct {
		CodeMode bool `json:"codeMode,omitzero"`
	} `json:"experimental,omitempty"`
}

var repoID = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)

func (s Settings) validateContext() error {
	if s.Timeout != "" {
		d, err := time.ParseDuration(s.Timeout)
		if err != nil || d < time.Second || d > time.Hour || d%time.Second != 0 {
			return errors.New("timeout must be whole seconds from 1s to 1h")
		}
	}
	for name, g := range s.Repositories {
		if !repoID.MatchString(name) || !filepath.IsAbs(g.Path) || len(g.Destinations) == 0 || len(g.Sources) == 0 {
			return errors.New("context.repositories requires owner/name, absolute path, sources and destinations")
		}
		for _, source := range g.Sources {
			if !filepath.IsAbs(source) && !repoID.MatchString(source) {
				return errors.New("invalid context.repositories source")
			}
		}
		for _, id := range g.Destinations {
			provider, model, ok := strings.Cut(id, "/")
			if _, known := Find(provider); !ok || !known || !modelName.MatchString(model) {
				return errors.New("context.repositories destinations require a preset provider/model")
			}
		}
	}
	return nil
}

// Load reads JSON without upgrading the home during previews. Only absence
// of the canonical file permits looking for the previous TOML file.
func Load(name string) (Settings, error) {
	data, err := home.ReadFile(name, 1<<20)
	if errors.Is(err, os.ErrNotExist) && filepath.Base(name) == "config.json" {
		name = filepath.Join(filepath.Dir(name), "config.toml")
		data, err = home.ReadFile(name, 1<<20)
	}
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	if filepath.Ext(name) == ".toml" {
		return loadTOML(name, data)
	}
	var d document
	if err := json.Unmarshal(data, &d, json.RejectUnknownMembers(true)); err != nil {
		var semantic *json.SemanticError
		var syntax *jsontext.SyntacticError
		if errors.As(err, &semantic) {
			return Settings{}, fmt.Errorf("%s: invalid or unknown setting %q", name, semantic.JSONPointer)
		}
		if errors.As(err, &syntax) {
			return Settings{}, fmt.Errorf("%s: invalid JSON at %q (byte %d)", name, syntax.JSONPointer, syntax.ByteOffset)
		}
		return Settings{}, fmt.Errorf("%s: invalid configuration", name)
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(data))
	for decoder.PeekKind() != 0 {
		tok, err := decoder.ReadToken()
		if err != nil || tok.Kind() == 'n' {
			return Settings{}, fmt.Errorf("%s: invalid value at %q", name, decoder.StackPointer())
		}
	}
	s := Settings{Schema: d.Schema, Provider: d.Provider, Models: d.Favorites, Endpoint: d.Endpoint, APIKeyEnv: d.APIKeyEnv, Timeout: d.Timeout, ReviewModels: d.Review, Repositories: d.Context.Repositories, CodeMode: d.Experimental.CodeMode}
	if d.Model != "" {
		provider, model, ok := strings.Cut(d.Model, "/")
		if !ok || model == "" || d.Provider != "" {
			return Settings{}, fmt.Errorf("%s: use model as provider/model or provider alone", name)
		}
		s.Provider, s.Model = provider, model
	}
	if err := s.validate(); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", name, err)
	}
	return s, nil
}

func encodeSettings(s Settings) ([]byte, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	d := document{Schema: s.Schema, Provider: s.Provider, Favorites: s.Models, Endpoint: s.Endpoint, APIKeyEnv: s.APIKeyEnv, Timeout: s.Timeout, Review: s.ReviewModels}
	if s.Model != "" {
		d.Model = s.Provider + "/" + s.Model
		d.Provider = ""
	}
	d.Context.Repositories = s.Repositories
	d.Experimental.CodeMode = s.CodeMode
	data, err := json.Marshal(d, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil || len(data) >= 1<<20 {
		return nil, errors.New("cannot encode config.json within 1 MiB")
	}
	return append(data, '\n'), nil
}

// Save atomically replaces the personal JSON configuration.
func Save(name string, s Settings) error {
	data, err := encodeSettings(s)
	if err != nil {
		return err
	}
	return home.WriteFile(name, data)
}

// MigrateSettings keeps the TOML original and installs a verified JSON file
// with a no-replace link so a concurrent settings edit always wins.
func MigrateSettings() error {
	name, err := Path()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	old := filepath.Join(filepath.Dir(name), "config.toml")
	if _, err := os.Lstat(old); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	s, err := Load(old)
	if err != nil {
		return err
	}
	data, err := encodeSettings(s)
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp(filepath.Dir(name), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	file := filepath.Join(temp, "config.json")
	defer os.Remove(file)
	if err := home.WriteFile(file, data); err != nil {
		return err
	}
	got, err := Load(file)
	if err != nil {
		return err
	}
	check, err := encodeSettings(got)
	if err != nil || !bytes.Equal(data, check) {
		return errors.New("could not verify migrated settings")
	}
	if err := os.Link(file, name); !errors.Is(err, os.ErrExist) {
		return err
	}
	_, err = Load(name)
	return err
}
