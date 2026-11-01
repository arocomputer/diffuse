package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/store"
)

func TestSetupWritesTheDiffuseReviewerWithoutPrompting(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	code, out, diagnostic := invoke(t, "setup", "--reviewer", "diffuse", "--provider", "anthropic", "--model", "some-model")
	if code != 0 || !strings.Contains(out, "ok Ready  diffuse · anthropic · model some-model") || !strings.Contains(out, "warn ANTHROPIC_API_KEY is not set") || !strings.Contains(out, "diffuse review --dry-run") {
		t.Fatalf("anthropic: %d %q %q", code, out, diagnostic)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, profile, err := agents.Open(); err != nil || profile.Kind != "diffuse" || profile.Provider != "anthropic" || client.Profile().Adapter != "messages-v1" {
		t.Fatalf("the written profile must be usable: %v", err)
	}
	if code, out, _ := invoke(t, "setup", "--reviewer", "diffuse", "--provider", "custom", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local"); code != 0 || !strings.Contains(out, "ok Ready  diffuse · custom · http://127.0.0.1:9/v1/chat/completions · model local") {
		t.Fatalf("custom provider: %d %s", code, out)
	}
	if _, profile, _ := agents.Open(); profile.Provider != "custom" || profile.Endpoint != "http://127.0.0.1:9/v1/chat/completions" {
		t.Fatalf("setup must replace the previous reviewer: %+v", profile)
	}
}

func TestEveryProviderPresetSetsUpWithItsOwnEndpointKeyAndDefaultModel(t *testing.T) {
	for _, preset := range store.All() {
		isolatedHome(t)
		args := []string{"setup", "--reviewer", "diffuse", "--provider", preset.ID}
		if preset.Model == "" {
			args = append(args, "--model", "local-model")
		}
		if code, out, diagnostic := invoke(t, args...); code != 0 {
			t.Fatalf("%s: %d %s %s", preset.ID, code, out, diagnostic)
		}
		profile, err := agents.Resolve()
		if err != nil {
			t.Fatalf("%s: %v", preset.ID, err)
		}
		if profile.Kind != "diffuse" || profile.Provider != preset.ID || profile.Protocol != preset.Protocol || profile.Endpoint != preset.Endpoint || (preset.Model != "" && profile.Model != preset.Model) || (preset.KeyEnv != "" && profile.APIKeyEnv != preset.KeyEnv) {
			t.Errorf("%s: profile %+v does not match its preset %+v", preset.ID, profile, preset)
		}
	}
}

func TestSetupRejectsIncompleteOrUnknownChoicesWithoutWriting(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{
		{},
		{"--reviewer", "gpt"},
		{"--reviewer", "diffuse"},
		{"--reviewer", "diffuse", "--provider", "quantum"},
		{"--reviewer", "diffuse", "--provider", "ollama"},
		{"--reviewer", "diffuse", "--provider", "custom", "--model", "m"},
		{"--reviewer", "diffuse", "--provider", "custom", "--endpoint", "http://127.0.0.1:9/x"},
		{"--reviewer", "diffuse", "--provider", "custom", "--endpoint", "http://unsafe.example/x", "--model", "m"},
		{"--reviewer", "diffuse", "--provider", "openai", "--endpoint", "http://127.0.0.1:9/x"},
		{"--reviewer", "claude", "--provider", "openai"},
		{"--reviewer", "codex", "--endpoint", "http://127.0.0.1:9/x"},
		{"--provider", "openai"},
		{"stray"},
	} {
		if code, _, _ := invoke(t, append([]string{"setup"}, args...)...); code != 2 {
			t.Errorf("setup %v: exit %d, want 2", args, code)
		}
	}
	path, _ := store.Path()
	if _, err := agents.Resolve(); err == nil {
		t.Fatalf("a rejected setup left a reviewer behind (config at %s)", path)
	}
	for old, hint := range map[string]string{"openai": "use --reviewer diffuse --provider openai", "api": "use --reviewer diffuse --provider custom"} {
		if code, _, diagnostic := invoke(t, "setup", "--reviewer", old); code != 2 || !strings.Contains(diagnostic, hint) {
			t.Errorf("--reviewer %s: exit %d, %q", old, code, diagnostic)
		}
	}
}

// TestSetupRejectsABadAgentModelBeforeInstalling pins that a model an agent would refuse
// stops setup before setupAgent prints, downloads or signs in anything, and saves nothing.
func TestSetupRejectsABadAgentModelBeforeInstalling(t *testing.T) {
	home := isolatedHome(t)
	for _, kind := range []string{"claude", "codex"} {
		code, out, diagnostic := invoke(t, "setup", "--reviewer", kind, "--model", "bad model")
		if code != 2 || out != "" || !strings.Contains(diagnostic, "invalid model identifier") {
			t.Fatalf("%s: exit %d, %q %q", kind, code, out, diagnostic)
		}
		if entries, _ := os.ReadDir(home); len(entries) != 0 {
			t.Fatalf("%s: setup wrote %v", kind, entries)
		}
	}
}

// TestThePrintedNameIsLowercase pins that the CLI names itself the way it names claude
// and codex: nothing it prints contains the capitalized product name.
func TestThePrintedNameIsLowercase(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	var calls atomic.Int32
	server := provider(t, &calls)
	for _, args := range [][]string{
		{"help"},
		{"setup"},
		{"setup", "--reviewer", "diffuse", "--provider", "custom", "--endpoint", server.URL + "/v1/chat/completions", "--model", "fake"},
		{"doctor"},
		{"review", "--dry-run", "--working", "--base", "HEAD"},
		{"review", "--working", "--base", "HEAD"},
		{"paths"},
		{"uninstall", "--dry-run"},
		{"completions", "bash"},
		{"completions", "zsh"},
		{"completions", "fish"},
		{"version"},
		{"bogus"},
	} {
		if _, out, diagnostic := invoke(t, args...); strings.Contains(out+diagnostic, "Diffuse") {
			t.Errorf("diffuse %s printed the capitalized name:\n%s%s", strings.Join(args, " "), out, diagnostic)
		}
	}
	saveSettings(t, store.Settings{Kind: "claude"})
	for _, args := range [][]string{{"doctor"}, {"review", "--dry-run", "--working", "--base", "HEAD"}} {
		if _, out, diagnostic := invoke(t, args...); strings.Contains(out+diagnostic, "Diffuse") {
			t.Errorf("diffuse %s printed the capitalized name:\n%s%s", strings.Join(args, " "), out, diagnostic)
		}
	}
}

func TestHeadlessDetection(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("SSH_CONNECTION", "10.0.0.1 22 10.0.0.2 51000")
	if !headless() {
		t.Fatal("an SSH session has no usable browser")
	}
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", ":0")
	if headless() {
		t.Fatal("a desktop session is not headless")
	}
}

var errNotFound = errors.New("not found")

func TestSignInOutputIsShownCalmlyWithTheLinkAndCodeIntact(t *testing.T) {
	var out bytes.Buffer
	quote := &quoteWriter{term: With(&out, false, false)}
	quote.Write([]byte("Opening browser to sign in…\nIf the browser didn't open, visit: https://claude.com/cai/oauth/authorize?code=true&state=abc\nPaste code here if prompted > "))
	quote.Flush()
	got := out.String()
	if strings.Contains(got, "Opening browser") || strings.Contains(got, "Paste code here") || !strings.Contains(got, "https://claude.com/cai/oauth/authorize?code=true&state=abc") || !strings.Contains(got, "Open this link to sign in") {
		t.Fatalf("got %q", got)
	}
	out.Reset()
	device := &quoteWriter{term: With(&out, false, false)}
	device.Write([]byte("Enter this one-time code: ABCD-EFGH\n"))
	device.Flush()
	if !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("a device code must never be hidden: %q", out.String())
	}
}

// scriptedPicker answers each list with the next index (negative cancels) and records
// the choices it was shown and which one was preselected.
func scriptedPicker(answers []int, shown *[][]Choice, preselected *[]int) picker {
	return func(title string, choices []Choice, selected int) (int, error) {
		*shown = append(*shown, choices)
		if preselected != nil {
			*preselected = append(*preselected, selected)
		}
		a := answers[0]
		answers = answers[1:]
		if a < 0 {
			return 0, ErrCancelled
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
	var shown [][]Choice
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
	presets := store.All()
	var shown [][]Choice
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
	if err != nil || got.Provider != store.Custom || got.Endpoint != "http://127.0.0.1:8000/v1/chat/completions" || got.Model != "my-model" {
		t.Fatalf("a URL: %+v %v", got, err)
	}
	if got, _ = chooseReviewer(scriptedPicker([]int{0, local}, &shown, nil), noPrompt(t), "given"); got.Model != "given" {
		t.Fatalf("the model flag skips the prompt: %+v", got)
	}
}

func TestCancellingAnyStepCancelsSetup(t *testing.T) {
	presets := store.All()
	var shown [][]Choice
	for name, test := range map[string]struct {
		picks []int
		ask   func(string) string
	}{
		"the reviewer list": {[]int{-1}, nil},
		"the provider list": {[]int{0, -1}, nil},
		"the URL prompt":    {[]int{0, len(presets)}, answers("")},
		"the model prompt":  {[]int{0, len(presets)}, answers("http://127.0.0.1:8000/v1/chat/completions", "")},
	} {
		if _, err := chooseReviewer(scriptedPicker(test.picks, &shown, nil), test.ask, ""); !errors.Is(err, ErrCancelled) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
