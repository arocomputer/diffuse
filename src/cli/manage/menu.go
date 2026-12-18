package manage

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

// picker shows a titled list and returns the index chosen; the real one is the arrow-key
// term.Select, tests pass a scripted one.
type picker func(title string, choices []term.Choice, selected int) (int, error)

// terminalPicker is the picker for a person at a terminal.
func terminalPicker(t *term.Term) picker {
	return func(title string, choices []term.Choice, selected int) (int, error) {
		return t.Select(title, choices, selected, os.Stdin)
	}
}

// chooseProvider asks for an endpoint and model only when the preset needs them.
func chooseProvider(pick picker, ask func(string) string, model string) (config.Settings, error) {
	settings := config.Settings{Model: model}
	presets := config.All()
	saved, _ := config.SavedProviders()
	var choices []term.Choice
	for _, p := range presets {
		detail := p.Name + ", needs " + p.KeyEnv
		if p.Local {
			detail = p.Name + ", a local server on 127.0.0.1"
		}
		note := ""
		if p.KeyEnv != "" && os.Getenv(p.KeyEnv) != "" {
			note = p.KeyEnv + " found"
		} else if slices.Contains(saved, p.ID) {
			note = "saved key"
		}
		choices = append(choices, term.Choice{Label: p.ID, Detail: detail, Note: note})
	}
	choices = append(choices, term.Choice{Label: "Your own URL…", Detail: "any OpenAI-style Chat Completions endpoint"})
	i, err := pick("Which provider?", choices, 0)
	if err != nil {
		return config.Settings{}, err
	}
	settings.Provider = config.Custom
	if i < len(presets) {
		settings.Provider = presets[i].ID
		if settings.Model == "" {
			settings.Model = presets[i].Model
		}
	}
	for settings.Provider == config.Custom && settings.Endpoint == "" {
		url := ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions):")
		switch {
		case url == "":
			return config.Settings{}, term.ErrCancelled
		case strings.HasPrefix(url, "http"):
			settings.Endpoint = url
		default:
			fmt.Fprintln(os.Stderr, "  Please enter a URL that starts with http.")
		}
	}
	if settings.Model == "" {
		if settings.Model = ask("Model name (the one your server has loaded):"); settings.Model == "" {
			return config.Settings{}, term.ErrCancelled
		}
	}
	return settings, nil
}
