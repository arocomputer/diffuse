package manage

import (
	"errors"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

var errNotFound = errors.New("not found")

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

func TestTheFirstListPutsDiffuseFirstAndMarksAgentsAlreadyOnPath(t *testing.T) {
	previous := lookPath
	lookPath = func(name string) (string, error) {
		if name == "claude" {
			return "/usr/bin/claude", nil
		}
		return "", errNotFound
	}
	t.Cleanup(func() { lookPath = previous })
	var shown [][]term.Choice
	var preselected []int
	got, err := chooseReviewer(scriptedPicker([]int{1}, &shown, &preselected), noPrompt(t), "")
	if err != nil || got.Kind != "claude" || got.Provider != "" {
		t.Fatalf("picked %+v, %v", got, err)
	}
	if len(shown) != 1 || preselected[0] != 0 || shown[0][0].Label != "diffuse" || shown[0][1].Label != "claude" || shown[0][2].Label != "codex" {
		t.Fatalf("the list must be diffuse, claude, codex with diffuse preselected: %+v %v", shown, preselected)
	}
	if shown[0][1].Note != "yours is left alone" || shown[0][2].Note != "" || shown[0][0].Note != "" {
		t.Fatalf("notes = %+v", shown[0])
	}
	if got, _ := chooseReviewer(scriptedPicker([]int{2}, &shown, nil), noPrompt(t), "opus"); got.Kind != "codex" || got.Model != "opus" {
		t.Fatalf("the model flag pre-answers an agent's model: %+v", got)
	}
}

func TestDiffuseOpensTheProviderListAndAsksForAModelOnlyWhenNeeded(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "x")
	t.Setenv("ANTHROPIC_API_KEY", "")
	presets := config.All()
	var shown [][]term.Choice
	got, err := chooseReviewer(scriptedPicker([]int{0, 0}, &shown, nil), noPrompt(t), "")
	if err != nil || got.Kind != "diffuse" || got.Provider != presets[0].ID || got.Model != presets[0].Model {
		t.Fatalf("the first provider with its default model: %+v %v", got, err)
	}
	if len(shown[1]) != len(presets)+1 || shown[1][len(presets)].Label != "Your own URL…" {
		t.Fatalf("the second list is the table plus a URL entry: %+v", shown[1])
	}
	notes := map[string]string{}
	for i, p := range presets {
		if shown[1][i].Label != p.ID {
			t.Fatalf("providers must keep table order: %q at %d", shown[1][i].Label, i)
		}
		notes[p.ID] = shown[1][i].Note
	}
	if notes["openai"] != "OPENAI_API_KEY found" || notes["anthropic"] != "" {
		t.Fatalf("notes = %v", notes)
	}
	local := -1
	for i, p := range presets {
		if p.Model == "" {
			local = i
			break
		}
	}
	got, err = chooseReviewer(scriptedPicker([]int{0, local}, &shown, nil), answers("qwen"), "")
	if err != nil || got.Provider != presets[local].ID || got.Model != "qwen" {
		t.Fatalf("a provider without a default asks for the model: %+v %v", got, err)
	}
	// "Your own URL" asks for the URL (again, after a bad one) and then the model.
	got, err = chooseReviewer(scriptedPicker([]int{0, len(presets)}, &shown, nil), answers("nonsense", "http://127.0.0.1:8000/v1/chat/completions", "my-model"), "")
	if err != nil || got.Provider != config.Custom || got.Endpoint != "http://127.0.0.1:8000/v1/chat/completions" || got.Model != "my-model" {
		t.Fatalf("a URL: %+v %v", got, err)
	}
	if got, _ = chooseReviewer(scriptedPicker([]int{0, local}, &shown, nil), noPrompt(t), "given"); got.Model != "given" {
		t.Fatalf("the model flag skips the prompt: %+v", got)
	}
}

func TestCancellingAnyStepCancelsSetup(t *testing.T) {
	presets := config.All()
	var shown [][]term.Choice
	for name, test := range map[string]struct {
		picks []int
		ask   func(string) string
	}{
		"the reviewer list": {[]int{-1}, nil},
		"the provider list": {[]int{0, -1}, nil},
		"the URL prompt":    {[]int{0, len(presets)}, answers("")},
		"the model prompt":  {[]int{0, len(presets)}, answers("http://127.0.0.1:8000/v1/chat/completions", "")},
	} {
		if _, err := chooseReviewer(scriptedPicker(test.picks, &shown, nil), test.ask, ""); !errors.Is(err, term.ErrCancelled) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
