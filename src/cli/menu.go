package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/providers"
	"github.com/arocomputer/diffuse/src/ui"
)

// providerIDs lists the preset providers, for help text.
func providerIDs() string {
	var ids []string
	for _, p := range providers.All() {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

// providerProfile turns a provider choice into settings: a preset (a name from the
// table), or "api" with the caller's own Chat Completions URL. The model defaults to the
// preset's; a local server or a custom URL has none, so it is asked for.
func providerProfile(provider, model, endpoint string, ask func(string) string) (config.Settings, string, error) {
	profile := config.Settings{Kind: "api", Model: model}
	label := ""
	if preset, ok := providers.Find(provider); ok {
		label = preset.Name
		profile.Endpoint, profile.APIKeyEnv = preset.Endpoint, preset.KeyEnv
		if preset.Protocol == "messages" {
			profile.Kind, profile.Endpoint = "anthropic", ""
		}
		if profile.Model == "" {
			profile.Model = preset.Model
		}
		if profile.Model == "" && interactive() {
			profile.Model = ask("Model name (the one your server has loaded):")
		}
	} else if provider == "api" {
		label = "your endpoint"
		profile.Endpoint = endpoint
		if profile.Endpoint == "" && interactive() {
			profile.Endpoint = ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions):")
		}
		if profile.Model == "" && interactive() {
			profile.Model = ask("Model name:")
		}
	} else {
		return profile, "", fmt.Errorf("unknown reviewer %q; use claude, codex, %s or api", provider, providerIDs())
	}
	if profile.Model == "" {
		return profile, "", fmt.Errorf("%s needs a model: pass --model", label)
	}
	if profile.Kind == "api" {
		if _, err := harness.New(harness.Config{Endpoint: profile.Endpoint, Model: profile.Model}); err != nil {
			return profile, "", fmt.Errorf("%s: %v", label, err)
		}
	}
	return profile, label + ", model " + profile.Model, nil
}

// picker shows a titled list and returns the index chosen; the real one is the arrow-key
// ui.Term.Select, tests pass a scripted one.
type picker func(title string, choices []ui.Choice, selected int) (int, error)

// terminalPicker is the picker for a person at a terminal.
func terminalPicker(term *ui.Term) picker {
	return func(title string, choices []ui.Choice, selected int) (int, error) {
		return term.Select(title, choices, selected, os.Stdin)
	}
}

// chooseReviewer shows the list, marking what the machine already has, and returns the
// reviewer key (and, if the person typed their own URL, that endpoint). Claude Code is
// preselected, so Enter alone takes the recommended path.
func chooseReviewer(pick picker, ask func(string) string) (choice, endpoint string, err error) {
	local := func(command string) string {
		if path, err := lookPath(command); err == nil && path != "" {
			return "yours is left alone"
		}
		return ""
	}
	key := func(name string) string {
		if os.Getenv(name) != "" {
			return name + " found"
		}
		return ""
	}
	ids := []string{"claude", "codex", "anthropic", "openai", "openrouter", "opencode", "more"}
	i, err := pick("How should Diffuse review your code?", []ui.Choice{
		{Label: "Claude Code", Detail: "its own copy, your Claude account", Note: local("claude")},
		{Label: "Codex", Detail: "its own copy, your ChatGPT account", Note: local("codex")},
		{Label: "Anthropic API", Detail: "needs ANTHROPIC_API_KEY", Note: key("ANTHROPIC_API_KEY")},
		{Label: "OpenAI API", Detail: "needs OPENAI_API_KEY", Note: key("OPENAI_API_KEY")},
		{Label: "OpenRouter", Detail: "needs OPENROUTER_API_KEY, many models", Note: key("OPENROUTER_API_KEY")},
		{Label: "OpenCode", Detail: "needs OPENCODE_API_KEY, OpenCode's model gateway", Note: key("OPENCODE_API_KEY")},
		{Label: "Another provider…", Detail: "Google, xAI, DeepSeek, Mistral, Ollama, LM Studio or your own URL"},
	}, 0)
	if err != nil || ids[i] != "more" {
		return ids[i%len(ids)], "", err
	}
	var rest []providers.Provider
	var choices []ui.Choice
	for _, p := range providers.All() {
		switch p.ID {
		case "anthropic", "openai", "openrouter", "opencode":
			continue
		}
		rest = append(rest, p)
		choices = append(choices, ui.Choice{Label: p.Name, Note: key(p.KeyEnv)})
	}
	choices = append(choices, ui.Choice{Label: "Your own URL…", Detail: "any OpenAI-style Chat Completions endpoint"})
	i, err = pick("Which provider?", choices, 0)
	if err != nil {
		return "", "", err
	}
	if i < len(rest) {
		return rest[i].ID, "", nil
	}
	for {
		url := ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions):")
		if strings.HasPrefix(url, "http") {
			return "api", url, nil
		}
		fmt.Fprintln(os.Stderr, "  Please enter a URL that starts with http.")
	}
}
