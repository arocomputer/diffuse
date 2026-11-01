package main

import (
	"errors"
	"testing"

	"github.com/arocomputer/diffuse/src/providers"
	"github.com/arocomputer/diffuse/src/ui"
)

// scriptedPicker answers each list with the next index (negative cancels) and records
// the choices it was shown.
func scriptedPicker(answers []int, shown *[][]ui.Choice) picker {
	return func(title string, choices []ui.Choice, selected int) (int, error) {
		*shown = append(*shown, choices)
		a := answers[0]
		answers = answers[1:]
		if a < 0 {
			return 0, ui.ErrCancelled
		}
		return a, nil
	}
}

func TestTheListMarksWhatTheMachineHasAndPutsClaudeCodeFirst(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "x")
	t.Setenv("ANTHROPIC_API_KEY", "")
	previous := lookPath
	lookPath = func(name string) (string, error) {
		if name == "claude" {
			return "/usr/bin/claude", nil
		}
		return "", errNotFound
	}
	t.Cleanup(func() { lookPath = previous })
	var shown [][]ui.Choice
	got, _, err := chooseReviewer(scriptedPicker([]int{3}, &shown), nil)
	if err != nil || got != "openai" {
		t.Fatalf("picked %q, %v", got, err)
	}
	notes := map[string]string{}
	for _, c := range shown[0] {
		notes[c.Label] = c.Note
	}
	if notes["Claude Code"] != "yours is left alone" || notes["OpenAI API"] != "OPENAI_API_KEY found" || notes["Anthropic API"] != "" {
		t.Fatalf("notes = %v", notes)
	}
	if shown[0][0].Label != "Claude Code" {
		t.Fatalf("the preselected first entry must be Claude Code, got %q", shown[0][0].Label)
	}
	if got, _, _ := chooseReviewer(scriptedPicker([]int{0}, &shown), nil); got != "claude" {
		t.Fatalf("the first entry must pick claude, got %q", got)
	}
}

func TestAnotherProviderOpensASecondListWithAPresetOrAURL(t *testing.T) {
	var shown [][]ui.Choice
	more := 6
	got, endpoint, err := chooseReviewer(scriptedPicker([]int{more, 0}, &shown), nil)
	if err != nil || endpoint != "" {
		t.Fatalf("%q %q %v", got, endpoint, err)
	}
	if _, ok := providers.Find(got); !ok {
		t.Fatalf("the first extra provider %q is not a preset", got)
	}
	for _, c := range shown[1] {
		if c.Label == "Anthropic" || c.Label == "OpenRouter" || c.Label == "OpenAI" {
			t.Fatalf("providers already in the first list must not repeat: %q", c.Label)
		}
	}
	// "Your own URL" is the last entry; a bad entry is asked again.
	answers := []string{"nonsense", "http://127.0.0.1:8000/v1/chat/completions"}
	ask := func(string) string { a := answers[0]; answers = answers[1:]; return a }
	last := len(shown[1]) - 1
	got, endpoint, err = chooseReviewer(scriptedPicker([]int{more, last}, &shown), ask)
	if err != nil || got != "api" || endpoint != "http://127.0.0.1:8000/v1/chat/completions" {
		t.Fatalf("a URL: %q %q %v", got, endpoint, err)
	}
}

func TestCancellingTheListCancelsSetup(t *testing.T) {
	var shown [][]ui.Choice
	if _, _, err := chooseReviewer(scriptedPicker([]int{-1}, &shown), nil); !errors.Is(err, ui.ErrCancelled) {
		t.Fatalf("got %v", err)
	}
}
