package manage

import (
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestModelChoicesRespectProviderBoundaries(t *testing.T) {
	for _, p := range config.All() {
		if p.KeyEnv != "" {
			t.Setenv(p.KeyEnv, "")
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "fixture")
	t.Setenv("PATH", "") // An installed claude counts as connected.
	saved := []string{"opencode-go"}
	const model = "opencode-go/group/model"
	s := config.Settings{Provider: "anthropic", Models: []string{"opencode/other", model}}
	models := []config.Model{{ID: model, Reasoning: true, Context: 4000}}
	choices := modelChoices(s, saved, models, false)
	if len(choices) != 1 || choices[0].Label != model || !strings.Contains(choices[0].Detail, "4000") {
		t.Fatal(choices)
	}
	choices = modelChoices(s, saved, models, true)
	found, disconnected := false, false
	for _, choice := range choices {
		if strings.HasPrefix(choice.Label, "anthropic/") {
			found = true
		}
		if choice.Label == "opencode/other" {
			disconnected = strings.Contains(choice.Detail, "Disconnected")
		}
	}
	if !found || !disconnected {
		t.Fatal("cannot edit shortlist", choices)
	}
	s.APIKeyEnv = "ALT_PROVIDER_KEY"
	t.Setenv(s.APIKeyEnv, "")
	s.Models = nil
	for _, choice := range modelChoices(s, saved, nil, false) {
		if !strings.HasPrefix(choice.Label, "opencode-go/") {
			t.Fatal("used another provider's credential", choice)
		}
	}
}

func TestTimeoutKeepsCustomDestinationAndShortlist(t *testing.T) {
	isolatedHome(t)
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	s := config.Settings{Provider: "custom", Endpoint: "http://127.0.0.1:8080/v1/chat/completions", Model: "test", APIKeyEnv: "CUSTOM_KEY", Models: []string{"openrouter/vendor/model"}}
	var shown [][]term.Choice
	if err := chooseTimeout(scriptedPicker([]int{3}, &shown, nil), path, s); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path)
	if err != nil || got.Endpoint != s.Endpoint || got.APIKeyEnv != s.APIKeyEnv || got.Timeout != "10m" || len(got.Models) != 1 || got.Models[0] != s.Models[0] {
		t.Fatal("timeout damaged config", err)
	}
}
