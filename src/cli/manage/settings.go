package manage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
)

const settingsUsage = `Usage: diffuse settings [--refresh]

Choose a reviewer, shortlist models, manage keys and set the review timeout.
--refresh downloads public model metadata from models.dev and exits.`

func settings(args []string, out, stderr io.Writer) int {
	t := term.New(out)
	if len(args) == 1 {
		switch args[0] {
		case "-h", "--help":
			fmt.Fprintln(out, settingsUsage)
			return 0
		case "--refresh":
			if err := refresh(t); err != nil {
				fmt.Fprintln(stderr, "diffuse settings:", err)
				return 1
			}
			return 0
		}
	}
	if len(args) != 0 || !term.Interactive() {
		fmt.Fprintln(stderr, settingsUsage)
		return 2
	}
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	pick := terminalPicker(t)
	cursor := 0
	for {
		s, err := config.Load(path)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse settings:", term.Text(err.Error()))
			return 1
		}
		active := "Choose a model"
		if resolved, err := s.Resolve(); err == nil {
			active = term.Text(resolved.Provider + "/" + resolved.Model)
		}
		list := "All connected models"
		if len(s.Models) > 0 {
			list = fmt.Sprintf("%d selected", len(s.Models))
		}
		timeout := s.Timeout
		if timeout == "" {
			timeout = "5m"
		}
		choices := []term.Choice{
			{Label: "Default model", Detail: active},
			{Label: "Models", Detail: list},
			{Label: "Connect a provider"},
			{Label: "Disconnect a provider"},
			{Label: "Review timeout", Detail: term.Text(timeout)},
			{Label: "Refresh models", Detail: "models.dev"},
			{Label: "Done"},
		}
		cursor, err = pick("diffuse settings", choices, cursor)
		if errors.Is(err, term.ErrCancelled) {
			return 0
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		switch cursor {
		case 0, 1:
			err = chooseModel(t, path, s, cursor == 1)
		case 2, 3:
			err = accountMenu(pick, cursor == 3, out, stderr)
		case 4:
			err = chooseTimeout(pick, path, s)
		case 5:
			err = refresh(t)
		default:
			return 0
		}
		if err != nil && !errors.Is(err, term.ErrCancelled) {
			t.Warn("Settings unchanged", term.Text(err.Error()))
		}
	}
}

func refresh(t *term.Term) error {
	stop := t.Working("Refreshing models")
	count, err := config.RefreshModels()
	stop()
	if err == nil {
		t.OK("Model catalog", fmt.Sprintf("%d tool-capable models", count))
	}
	return err
}

func accountMenu(pick picker, disconnect bool, out, stderr io.Writer) error {
	saved, err := config.SavedProviders()
	if err != nil {
		return err
	}
	var choices []term.Choice
	for _, p := range config.All() {
		stored := slices.Contains(saved, p.ID)
		if p.Local || disconnect && !stored {
			continue
		}
		note := ""
		if stored {
			note = "saved key"
			if p.ID == config.ChatGPT {
				note = "signed in"
			}
		}
		if os.Getenv(p.KeyEnv) != "" {
			note = p.KeyEnv + " set"
		}
		choices = append(choices, term.Choice{Label: p.ID, Detail: p.Name, Note: note})
	}
	if len(choices) == 0 {
		return errors.New("no saved keys. To disconnect an environment key, unset its variable")
	}
	title := "Connect a provider"
	if disconnect {
		title = "Disconnect a provider"
	}
	i, err := pick(title, choices, 0)
	if err != nil {
		return err
	}
	provider := choices[i].Label

	if disconnect || provider == "opencode" {
		action := "Save an unverified OpenCode key offline"
		if disconnect {
			action = "Sign out of " + provider
		}
		confirm, err := pick(action+"?", []term.Choice{{Label: "Cancel"}, {Label: action}}, 0)
		if err != nil || confirm == 0 {
			return err
		}
	}
	if disconnect {
		logout(provider, out, stderr)
		return nil
	}
	if provider == config.ChatGPT {
		_, err := signInChatGPT(stderr, "")
		return err
	}
	profile, err := (config.Settings{Provider: provider}).Resolve()
	if err != nil {
		return err
	}
	return enterKey(profile, stderr, provider == "opencode")
}

func saveSettings(path string, s config.Settings) error {
	resolved, err := s.Resolve()
	if err != nil {
		return err
	}
	if _, err := harness.FromSettings(resolved, ""); err != nil {
		return err
	}
	return config.Save(path, s)
}

func chooseTimeout(pick picker, path string, s config.Settings) error {
	if s.Provider == "" {
		return errors.New("choose a default model first")
	}
	values := []string{"1m", "2m", "5m", "10m", "15m", "30m", "1h"}
	if s.Timeout != "" && !slices.Contains(values, s.Timeout) {
		values = append(values, s.Timeout)
	}
	var choices []term.Choice
	selected := 2
	for i, d := range values {
		if d == s.Timeout {
			selected = i
		}
		choices = append(choices, term.Choice{Label: term.Text(d)})
	}
	i, err := pick("Review timeout", choices, selected)
	if err != nil {
		return err
	}
	s.Timeout = values[i]
	return saveSettings(path, s)
}

func chooseModel(t *term.Term, path string, s config.Settings, multi bool) error {
	if multi && s.Provider == "" {
		return errors.New("choose a default model first")
	}
	saved, err := config.SavedProviders()
	if err != nil {
		return err
	}
	models, err := config.CachedModels()
	if err != nil {
		t.Warn("Using built-in models", term.Text(err.Error()))
	}
	planModels, err := config.PlanModels()
	if err != nil {
		return err
	}
	models = append(models, planModels...)
	if len(models) == 0 {
		t.Say("Use Refresh models for more choices.")
	}
	choices := modelChoices(s, saved, models, multi)
	if len(choices) == 0 {
		return errors.New("connect a provider or edit Models. For a local or custom server, use 'diffuse setup'")
	}
	title := "Default model"
	var checked []bool
	if multi {
		title = "Models · none means all"
		checked = make([]bool, len(choices))
	}
	selected := 0
	resolved, _ := s.Resolve()
	for i, c := range choices {
		if c.Label == resolved.Provider+"/"+resolved.Model {
			selected = i
		}
		if multi {
			checked[i] = slices.Contains(s.Models, c.Label)
		}
	}
	index, err := t.Search(title, choices, selected, checked, os.Stdin)
	if err != nil {
		return err
	}
	if multi {
		s.Models = nil
		for i, on := range checked {
			if on {
				s.Models = append(s.Models, choices[i].Label)
			}
		}
	} else {
		provider, model, _ := strings.Cut(choices[index].Label, "/")
		if provider != s.Provider {
			if s.Endpoint != "" || s.APIKeyEnv != "" {
				confirm, err := terminalPicker(t)("Replace endpoint and key variable?", []term.Choice{{Label: "Cancel"}, {Label: "Switch to " + provider}}, 0)
				if err != nil || confirm == 0 {
					return err
				}
			}
			s.Provider, s.Endpoint, s.APIKeyEnv = provider, "", ""
		}
		s.Model = model
	}
	return saveSettings(path, s)
}

func modelChoices(s config.Settings, saved []string, models []config.Model, multi bool) []term.Choice {
	connected := map[string]bool{}
	entries := map[string]string{}
	for _, p := range config.All() {
		if p.Local {
			continue
		}
		connected[p.ID] = os.Getenv(p.KeyEnv) != "" || slices.Contains(saved, p.ID)
		if p.ID == s.Provider && s.APIKeyEnv != "" && s.APIKeyEnv != p.KeyEnv {
			connected[p.ID] = os.Getenv(s.APIKeyEnv) != ""
		}
		if p.Model != "" {
			entries[p.ID+"/"+p.Model] = "Built-in · tools"
		}
	}
	for _, id := range s.Models {
		if entries[id] == "" {
			entries[id] = "Shortlist · capabilities unknown"
		}
	}
	if id := s.Provider + "/" + s.Model; config.HostedModelID(id) && entries[id] == "" {
		entries[id] = "Configured · capabilities unknown"
	}
	for _, m := range models {
		detail := "Tools"
		if m.Context > 0 {
			detail += fmt.Sprintf(" · %d context", m.Context)
		}
		if m.Reasoning {
			detail += " · reasoning"
		}
		entries[m.ID] = detail
	}
	var choices []term.Choice
	for id, detail := range entries {
		provider, _, _ := strings.Cut(id, "/")
		pinned := slices.Contains(s.Models, id)
		if !connected[provider] {
			if !multi || !pinned {
				continue
			}
			detail = "Disconnected · " + detail
		}
		if !multi && len(s.Models) > 0 && !pinned {
			continue
		}
		choices = append(choices, term.Choice{Label: id, Detail: detail})
	}
	slices.SortFunc(choices, func(a, b term.Choice) int { return strings.Compare(a.Label, b.Label) })
	return choices
}
