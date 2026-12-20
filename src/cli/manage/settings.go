package manage

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/reviews"
)

const settingsUsage = `Usage: diffuse settings [--refresh]

Choose review models, choose favorites, manage keys and set the review timeout.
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
			timeout = "10m"
		}
		choices := []term.Choice{
			{Label: "Default model", Detail: active},
			{Label: "Review models", Detail: "Levels, verification and alternatives"},
			{Label: "Favorites", Detail: list},
			{Label: "Connect a provider"},
			{Label: "Disconnect a provider"},
			{Label: "Review timeout", Detail: term.Text(timeout)},
			{Label: "Refresh models", Detail: "models.dev"},
			{Label: "Done"},
		}
		cursor, err = pick("Diffuse Settings", choices, cursor)
		if errors.Is(err, term.ErrCancelled) {
			return 0
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		switch cursor {
		case 0, 2:
			err = chooseModel(t, path, s, cursor == 2)
		case 1:
			err = chooseReviewModels(t, path, s)
		case 3, 4:
			err = accountMenu(pick, cursor == 4, out, stderr)
		case 5:
			err = chooseTimeout(pick, path, s)
		case 6:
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
	if provider == config.Claude {
		return connectClaude(stderr, false)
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

func connectedChoices(t *term.Term, s config.Settings, multi bool) ([]term.Choice, error) {
	saved, err := config.SavedProviders()
	if err != nil {
		return nil, err
	}
	models, err := config.CachedModels()
	if err != nil {
		t.Warn("Using built-in models", term.Text(err.Error()))
	}
	planModels, err := config.PlanModels()
	if err != nil {
		return nil, err
	}
	models = append(models, planModels...)
	if len(models) == 0 {
		t.Say("Use Refresh models for more choices.")
	}
	choices := modelChoices(s, saved, models, multi)
	recent := map[string]time.Time{}
	_ = reviews.Metadata(func(_ reviews.Store, r reviews.Record) {
		if r.Result != nil && r.Scope.Provider != "" && r.State == reviews.Completed {
			id := r.Scope.Provider + "/" + r.Result.Profile.Model
			if recent[id].Before(r.UpdatedAt) {
				recent[id] = r.UpdatedAt
			}
		}
	})
	pinned := map[string]bool{}
	for _, id := range s.Models {
		pinned[id] = true
	}
	for i, c := range choices {
		switch {
		case pinned[c.Label]:
			choices[i].Note = "★"
		case !recent[c.Label].IsZero():
			choices[i].Note = "Recent"
		}
	}
	slices.SortStableFunc(choices, func(a, b term.Choice) int {
		if pinned[a.Label] != pinned[b.Label] {
			if pinned[a.Label] {
				return -1
			}
			return 1
		}
		return recent[b.Label].Compare(recent[a.Label])
	})
	return choices, nil
}

func chooseReviewModels(t *term.Term, path string, s config.Settings) error {
	if s.Provider == "" {
		return errors.New("choose a default model first")
	}
	m := &s.ReviewModels
	pick := terminalPicker(t)
	cursor := 0
	for {
		auto := "Off"
		if m.Auto {
			auto = "On"
		}
		menu := []term.Choice{
			{Label: "Medium", Detail: cmp.Or(m.Medium, "Unassigned")},
			{Label: "Deep", Detail: cmp.Or(m.Deep, "Unassigned")},
			{Label: "Verification", Detail: cmp.Or(m.Verification, "Same as reviewer")},
			{Label: "Auto", Detail: auto},
			{Label: "Alternate reviewers", Detail: fmt.Sprintf("%d selected", len(m.Alternates))},
			{Label: "Back"},
		}
		i, err := pick("Review models", menu, cursor)
		if err != nil || i == len(menu)-1 {
			return err
		}
		cursor = i
		if i == 3 {
			m.Auto = !m.Auto
		} else {
			choices, err := connectedChoices(t, s, false)
			if err != nil {
				return err
			}
			if i == 4 {
				m.Alternates, err = chooseAlternates(t, choices, m.Alternates)
				if err != nil {
					return err
				}
			} else {
				slot := []*string{&m.Medium, &m.Deep, &m.Verification}[i]
				reset := "Clear assignment"
				if i == 2 {
					reset = "Use reviewer"
				}
				choices = append([]term.Choice{{Label: reset}}, choices...)
				selected := slices.IndexFunc(choices, func(c term.Choice) bool { return c.Label == *slot })
				index, err := t.Search(menu[i].Label, choices, max(0, selected), nil, os.Stdin)
				if err != nil {
					return err
				}
				*slot = ""
				if index > 0 {
					*slot = choices[index].Label
				}
			}
		}
		if err := saveSettings(path, s); err != nil {
			return err
		}
	}
}

func chooseAlternates(t *term.Term, choices []term.Choice, current []string) ([]string, error) {
	var ordered []term.Choice
	for _, id := range current {
		ordered = append(ordered, term.Choice{Label: id, Detail: "Configured"})
	}
	for _, c := range choices {
		if !slices.Contains(current, c.Label) {
			ordered = append(ordered, c)
		}
	}
	if len(ordered) == 0 {
		return nil, errors.New("connect a provider first")
	}
	checked := make([]bool, len(ordered))
	for i := range current {
		checked[i] = true
	}
	if _, err := t.Search("Alternate reviewers", ordered, 0, checked, os.Stdin); err != nil {
		return nil, err
	}
	var ids []string
	for i, on := range checked {
		if on {
			ids = append(ids, ordered[i].Label)
		}
	}
	return ids, nil
}

func chooseModel(t *term.Term, path string, s config.Settings, multi bool) error {
	if multi && s.Provider == "" {
		return errors.New("choose a default model first")
	}
	choices, err := connectedChoices(t, s, multi)
	if err != nil {
		return err
	}
	if len(choices) == 0 {
		return errors.New("connect a provider or edit favorites. For a local or custom server, use 'diffuse setup'")
	}
	title := "Default model"
	var checked []bool
	if multi {
		title = "Favorites · none means all"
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
		if p.ID == config.Claude {
			_, err := exec.LookPath("claude")
			connected[p.ID] = err == nil
		}
		if p.Model != "" {
			entries[p.ID+"/"+p.Model] = "Built-in · tools"
		}
	}
	for _, id := range s.Models {
		if entries[id] == "" {
			entries[id] = "Favorite · capabilities unknown"
		}
	}
	r := s.ReviewModels
	for _, id := range append([]string{s.Provider + "/" + s.Model, r.Medium, r.Deep, r.Verification}, r.Alternates...) {
		if config.HostedModelID(id) && entries[id] == "" {
			entries[id] = "Configured · capabilities unknown"
		}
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
