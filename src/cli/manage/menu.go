package manage

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

type picker func(title string, choices []term.Choice, selected int) (int, error)

func terminalPicker(t *term.Term) picker {
	return func(title string, choices []term.Choice, selected int) (int, error) {
		return t.Select(title, choices, selected, os.Stdin)
	}
}

func chooseProvider(pick picker, ask func(string) string, model string) (config.Settings, error) {
	settings := config.Settings{Model: model}
	presets := config.All()
	saved, _ := config.SavedProviders()
	var choices []term.Choice
	for _, p := range presets {
		detail := p.Name + " · " + p.KeyEnv
		if p.ID == config.ChatGPT {
			detail = "Plan · diffuse login chatgpt"
		} else if p.ID == config.Claude {
			detail = "Plan · your Claude Code program"
		} else if p.Local {
			detail = p.Name + " · 127.0.0.1"
		}
		note := ""
		if p.KeyEnv != "" && os.Getenv(p.KeyEnv) != "" {
			note = p.KeyEnv + " found"
		} else if slices.Contains(saved, p.ID) {
			note = "saved key"
			if p.ID == config.ChatGPT {
				note = "signed in"
			}
		}
		choices = append(choices, term.Choice{Label: p.ID, Detail: detail, Note: note})
	}
	choices = append(choices, term.Choice{Label: "Your own URL…", Detail: "any OpenAI-style Chat Completions endpoint"})
	i, err := pick("Provider", choices, 0)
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
		url := ask("Chat Completions URL:")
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
		question := "Model:"
		if settings.Provider == config.ChatGPT {
			question = "ChatGPT model:"
		}
		if settings.Model = ask(question); settings.Model == "" {
			return config.Settings{}, term.ErrCancelled
		}
	}
	return settings, nil
}
