package config

import (
	"errors"
	"regexp"
	"strings"
)

// ReviewModels lists the operator-approved destinations for optional review modes.
type ReviewModels struct {
	Medium       string            `toml:"medium,omitempty"`
	Deep         string            `toml:"deep,omitempty"`
	Verification string            `toml:"verification,omitempty"`
	Auto         bool              `toml:"auto,omitempty"`
	Alternates   []string          `toml:"alternates,omitempty"`
	Labs         map[string]string `toml:"labs,omitempty"`
}

var labName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

// ValidLab accepts stable lab identifiers, including operator-defined names.
func ValidLab(lab string) bool { return labName.MatchString(lab) }

func (r ReviewModels) validate(s Settings) error {
	valid := func(id string) bool {
		p, m, ok := strings.Cut(id, "/")
		if !ok || !modelName.MatchString(m) {
			return false
		}
		_, known := Find(p)
		return known || p == Custom && s.Provider == Custom
	}
	for _, id := range []string{r.Medium, r.Deep, r.Verification} {
		if id != "" && !valid(id) {
			return errors.New("review_models requires provider/model identifiers")
		}
	}
	seen := map[string]bool{}
	for _, id := range r.Alternates {
		if !valid(id) || seen[id] {
			return errors.New("review_models.alternates requires distinct provider/model identifiers")
		}
		seen[id] = true
	}
	for id, lab := range r.Labs {
		if !valid(id) || !ValidLab(lab) {
			return errors.New("review_models.labs maps provider/model identifiers to lowercase lab names")
		}
	}
	return nil
}

// ForModel resolves a configured choice without carrying credentials across providers.
func (s Settings) ForModel(id string) (Settings, error) {
	if id == "" || id == s.Provider+"/"+s.Model {
		return s, nil
	}
	p, m, ok := strings.Cut(id, "/")
	if !ok || m == "" {
		return Settings{}, errors.New("expected a provider/model identifier")
	}
	next := Settings{Provider: p, Model: m, Timeout: s.Timeout}
	if p == s.Provider {
		next.APIKeyEnv = s.APIKeyEnv
		if p == Custom {
			next.Endpoint = s.Endpoint
		}
	}
	return next.Resolve()
}
