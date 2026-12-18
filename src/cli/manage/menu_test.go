package manage

import (
	"errors"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

// scriptedPicker answers each list with the next index (negative cancels) and records
// the choices it was shown and which one was preselected.
func scriptedPicker(answers []int, shown *[][]term.Choice, preselected *[]int) picker {
	return func(title string, choices []term.Choice, selected int) (int, error) {
		*shown = append(*shown, choices)
		if preselected != nil {
			*preselected = append(*preselected, selected)
		}
		a := answers[0]
		answers = answers[1:]
		if a < 0 {
			return 0, term.ErrCancelled
		}
		return a, nil
	}
}

// noPrompt is an ask that must not be reached.
func noPrompt(t *testing.T) func(string) string {
	return func(question string) string {
		t.Fatalf("unexpected prompt %q", question)
		return ""
	}
}

// answers returns an ask that replies with each string in turn.
func answers(replies ...string) func(string) string {
	return func(string) string {
		a := replies[0]
		replies = replies[1:]
		return a
	}
}

func TestDiffuseOpensTheProviderListAndAsksForAModelOnlyWhenNeeded(t *testing.T) {
	savedGo(t)
	t.Setenv("OPENAI_API_KEY", "x")
	t.Setenv("ANTHROPIC_API_KEY", "")
	presets := config.All()
	var shown [][]term.Choice
	got, err := chooseProvider(scriptedPicker([]int{0}, &shown, nil), noPrompt(t), "")
	if err != nil || got.Provider != presets[0].ID || got.Model != presets[0].Model {
		t.Fatalf("the first provider with its default model: %+v %v", got, err)
	}
	if len(shown[0]) != len(presets)+1 || shown[0][len(presets)].Label != "Your own URL…" {
		t.Fatalf("the provider list is the table plus a URL entry: %+v", shown[0])
	}
	notes := map[string]string{}
	for i, p := range presets {
		if shown[0][i].Label != p.ID {
			t.Fatalf("providers must keep table order: %q at %d", shown[0][i].Label, i)
		}
		notes[p.ID] = shown[0][i].Note
	}
	if notes["openai"] != "OPENAI_API_KEY found" || notes["anthropic"] != "" || notes["opencode-go"] != "saved key" {
		t.Fatalf("notes = %v", notes)
	}
	local := -1
	for i, p := range presets {
		if p.Model == "" {
			local = i
			break
		}
	}
	got, err = chooseProvider(scriptedPicker([]int{local}, &shown, nil), answers("qwen"), "")
	if err != nil || got.Provider != presets[local].ID || got.Model != "qwen" {
		t.Fatalf("a provider without a default asks for the model: %+v %v", got, err)
	}
	// "Your own URL" asks for the URL (again, after a bad one) and then the model.
	got, err = chooseProvider(scriptedPicker([]int{len(presets)}, &shown, nil), answers("nonsense", "http://127.0.0.1:8000/v1/chat/completions", "my-model"), "")
	if err != nil || got.Provider != config.Custom || got.Endpoint != "http://127.0.0.1:8000/v1/chat/completions" || got.Model != "my-model" {
		t.Fatalf("a URL: %+v %v", got, err)
	}
	if got, _ = chooseProvider(scriptedPicker([]int{local}, &shown, nil), noPrompt(t), "given"); got.Model != "given" {
		t.Fatalf("the model flag skips the prompt: %+v", got)
	}
}

func TestCancellingAnyStepCancelsSetup(t *testing.T) {
	isolatedHome(t)
	presets := config.All()
	var shown [][]term.Choice
	for name, test := range map[string]struct {
		picks []int
		ask   func(string) string
	}{

		"the provider list": {[]int{-1}, nil},
		"the URL prompt":    {[]int{len(presets)}, answers("")},
		"the model prompt":  {[]int{len(presets)}, answers("http://127.0.0.1:8000/v1/chat/completions", "")},
	} {
		if _, err := chooseProvider(scriptedPicker(test.picks, &shown, nil), test.ask, ""); !errors.Is(err, term.ErrCancelled) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
