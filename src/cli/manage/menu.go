// The setup lists: which reviewer, then, for diffuse, which provider, drawn with the
// arrow-key term.Select for a person at the terminal and scripted in tests.

package manage

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

// lookPath is exec.LookPath, replaceable in tests.
var lookPath = exec.LookPath

// picker shows a titled list and returns the index chosen; the real one is the arrow-key
// term.Select, tests pass a scripted one.
type picker func(title string, choices []term.Choice, selected int) (int, error)

// terminalPicker is the picker for a person at a terminal.
func terminalPicker(t *term.Term) picker {
	return func(title string, choices []term.Choice, selected int) (int, error) {
		return t.Select(title, choices, selected, os.Stdin)
	}
}

// chooseReviewer runs the setup lists: which reviewer, then, for diffuse, which provider
// (a URL for a custom one, and a model when the provider has no default and model is
// empty). diffuse is preselected, so Enter alone takes the built-in reviewer. Backing out
// of a list, or an empty answer, cancels with term.ErrCancelled.
func chooseReviewer(pick picker, ask func(string) string, model string) (config.Settings, error) {
	local := func(command string) string {
		if path, err := lookPath(command); err == nil && path != "" {
			return "yours is left alone"
		}
		return ""
	}
	kinds := []string{"diffuse", "claude", "codex"}
	i, err := pick("How should diffuse review your code?", []term.Choice{
		{Label: "diffuse", Detail: "built-in reviewer, bring your own provider key"},
		{Label: "claude", Detail: "Claude Code, your Claude account", Note: local("claude")},
		{Label: "codex", Detail: "Codex, your ChatGPT account", Note: local("codex")},
	}, 0)
	if err != nil {
		return config.Settings{}, err
	}
	settings := config.Settings{Kind: kinds[i], Model: model}
	if settings.Kind != "diffuse" {
		return settings, nil
	}
	presets := config.All()
	var choices []term.Choice
	for _, p := range presets {
		detail := p.Name + ", needs " + p.KeyEnv
		if p.Local {
			detail = p.Name + ", a local server on 127.0.0.1"
		}
		note := ""
		if p.KeyEnv != "" && os.Getenv(p.KeyEnv) != "" {
			note = p.KeyEnv + " found"
		}
		choices = append(choices, term.Choice{Label: p.ID, Detail: detail, Note: note})
	}
	choices = append(choices, term.Choice{Label: "Your own URL…", Detail: "any OpenAI-style Chat Completions endpoint"})
	if i, err = pick("Which provider?", choices, 0); err != nil {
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
