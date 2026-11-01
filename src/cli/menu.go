package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/store"
)

// providerIDs lists the preset providers, for help text.
func providerIDs() string {
	var ids []string
	for _, p := range store.All() {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

// diffuseSettings checks the diffuse reviewer's settings the way a review will (a known
// provider, an endpoint only for custom, a model when the provider has no default, a
// usable URL) and returns them with the model filled in.
func diffuseSettings(provider, model, endpoint string) (store.Settings, error) {
	settings := store.Settings{Kind: "diffuse", Provider: provider, Model: model, Endpoint: endpoint}
	resolved, err := settings.Resolve()
	if err != nil {
		return settings, err
	}
	if _, err := agents.NewDiffuse(agents.DiffuseConfig{Protocol: resolved.Protocol, Endpoint: resolved.Endpoint, Model: resolved.Model}); err != nil {
		return settings, err
	}
	settings.Model = resolved.Model
	return settings, nil
}

// reviewerName describes resolved settings in a line: `diffuse · openrouter · model M`
// (a custom provider shows its URL), or the agent's kind and, when one was chosen, its
// model.
func reviewerName(s store.Settings) string {
	if s.Kind != "diffuse" {
		if s.Model != "" {
			return s.Kind + " · model " + terminalText(s.Model)
		}
		return s.Kind
	}
	provider := s.Provider
	if provider == store.Custom {
		provider += " · " + terminalText(s.Endpoint)
	}
	return "diffuse · " + provider + " · model " + terminalText(s.Model)
}

// picker shows a titled list and returns the index chosen; the real one is the arrow-key
// Term.Select, tests pass a scripted one.
type picker func(title string, choices []Choice, selected int) (int, error)

// terminalPicker is the picker for a person at a terminal.
func terminalPicker(term *Term) picker {
	return func(title string, choices []Choice, selected int) (int, error) {
		return term.Select(title, choices, selected, os.Stdin)
	}
}

// chooseReviewer runs the setup lists: which reviewer, then, for diffuse, which provider
// (a URL for a custom one, and a model when the provider has no default and model is
// empty). diffuse is preselected, so Enter alone takes the built-in reviewer. Backing out
// of a list, or an empty answer, cancels with ErrCancelled.
func chooseReviewer(pick picker, ask func(string) string, model string) (store.Settings, error) {
	local := func(command string) string {
		if path, err := lookPath(command); err == nil && path != "" {
			return "yours is left alone"
		}
		return ""
	}
	kinds := []string{"diffuse", "claude", "codex"}
	i, err := pick("How should diffuse review your code?", []Choice{
		{Label: "diffuse", Detail: "built-in reviewer, bring your own provider key"},
		{Label: "claude", Detail: "Claude Code, your Claude account", Note: local("claude")},
		{Label: "codex", Detail: "Codex, your ChatGPT account", Note: local("codex")},
	}, 0)
	if err != nil {
		return store.Settings{}, err
	}
	settings := store.Settings{Kind: kinds[i], Model: model}
	if settings.Kind != "diffuse" {
		return settings, nil
	}
	presets := store.All()
	var choices []Choice
	for _, p := range presets {
		detail := p.Name + ", needs " + p.KeyEnv
		if p.Local {
			detail = p.Name + ", a local server on 127.0.0.1"
		}
		note := ""
		if p.KeyEnv != "" && os.Getenv(p.KeyEnv) != "" {
			note = p.KeyEnv + " found"
		}
		choices = append(choices, Choice{Label: p.ID, Detail: detail, Note: note})
	}
	choices = append(choices, Choice{Label: "Your own URL…", Detail: "any OpenAI-style Chat Completions endpoint"})
	if i, err = pick("Which provider?", choices, 0); err != nil {
		return store.Settings{}, err
	}
	settings.Provider = store.Custom
	if i < len(presets) {
		settings.Provider = presets[i].ID
		if settings.Model == "" {
			settings.Model = presets[i].Model
		}
	}
	for settings.Provider == store.Custom && settings.Endpoint == "" {
		url := ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions):")
		switch {
		case url == "":
			return store.Settings{}, ErrCancelled
		case strings.HasPrefix(url, "http"):
			settings.Endpoint = url
		default:
			fmt.Fprintln(os.Stderr, "  Please enter a URL that starts with http.")
		}
	}
	if settings.Model == "" {
		if settings.Model = ask("Model name (the one your server has loaded):"); settings.Model == "" {
			return store.Settings{}, ErrCancelled
		}
	}
	return settings, nil
}
