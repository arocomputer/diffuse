package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/backend"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/providers"
	"github.com/arocomputer/diffuse/src/ui"
)

func TestSetupWritesAnAPIReviewerWithoutPrompting(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	code, out, diagnostic := invoke(t, "setup", "--reviewer", "anthropic", "--model", "some-model")
	if code != 0 || !strings.Contains(out, "ok Ready  Anthropic, model some-model") || !strings.Contains(out, "warn ANTHROPIC_API_KEY is not set") || !strings.Contains(out, "diffuse review --dry-run") {
		t.Fatalf("anthropic: %d %q %q", code, out, diagnostic)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, profile, err := backend.Open(); err != nil || profile.Kind != "anthropic" || client.Profile().Adapter != "messages-v1" {
		t.Fatalf("the written profile must be the default and usable: %v", err)
	}
	if code, _, _ := invoke(t, "setup", "--reviewer", "api", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local"); code != 0 {
		t.Fatalf("api reviewer: %d", code)
	}
	if _, profile, _ := backend.Open(); profile.Kind != "api" {
		t.Fatalf("setup must replace the default reviewer: %+v", profile)
	}
}

func TestEveryProviderPresetSetsUpWithItsOwnEndpointKeyAndDefaultModel(t *testing.T) {
	for _, preset := range providers.All() {
		isolatedHome(t)
		args := []string{"setup", "--reviewer", preset.ID}
		if preset.Model == "" {
			args = append(args, "--model", "local-model")
		}
		if code, out, diagnostic := invoke(t, args...); code != 0 {
			t.Fatalf("%s: %d %s %s", preset.ID, code, out, diagnostic)
		}
		profile, err := backend.Resolve()
		if err != nil {
			t.Fatalf("%s: %v", preset.ID, err)
		}
		wantKind := "api"
		if preset.Protocol == "messages" {
			wantKind = "anthropic"
		}
		if profile.Endpoint != preset.Endpoint {
			t.Errorf("%s: endpoint %q, want %q", preset.ID, profile.Endpoint, preset.Endpoint)
		}
		if profile.Kind != wantKind || (preset.Model != "" && profile.Model != preset.Model) || (preset.KeyEnv != "" && profile.APIKeyEnv != preset.KeyEnv) {
			t.Errorf("%s: profile %+v does not match its preset %+v", preset.ID, profile, preset)
		}
	}
}

func TestSetupRejectsIncompleteOrUnknownChoicesWithoutWriting(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{}, {"--reviewer", "gpt"}, {"--reviewer", "ollama"}, {"--reviewer", "api", "--model", "m"}, {"--reviewer", "api", "--endpoint", "http://unsafe.example/x", "--model", "m"}, {"stray"}} {
		if code, _, _ := invoke(t, append([]string{"setup"}, args...)...); code != 2 {
			t.Errorf("setup %v: exit %d, want 2", args, code)
		}
	}
	path, _ := config.Path()
	if _, err := backend.Resolve(); err == nil {
		t.Fatalf("a rejected setup left a reviewer behind (config at %s)", path)
	}
}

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

func TestUpdateReportsEachManagedAgentWithoutInstallingUnrequestedOnes(t *testing.T) {
	isolatedHome(t)
	code, out, _ := invoke(t, "update")
	if code != 0 || !strings.Contains(out, "Claude Code  not installed") || !strings.Contains(out, "Codex  not installed") || !strings.Contains(out, "no release channel yet") {
		t.Fatalf("update: %d %s", code, out)
	}
	if code, _, _ := invoke(t, "update", "now"); code != 2 {
		t.Fatalf("update takes no arguments, exit %d", code)
	}
}

func TestDoctorSaysWhenTheManagedAgentIsNotInstalled(t *testing.T) {
	isolatedHome(t)
	invoke(t, "setup", "--reviewer", "api", "--endpoint", "http://127.0.0.1:9/x", "--model", "m")
	saveSettings(t, config.Settings{Kind: "claude"})
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "FAIL installed  Claude Code is not installed; run 'diffuse setup'") || strings.Contains(out, "starts in the sandbox") || !strings.Contains(out, "Something needs attention") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := backend.Open(); err == nil || !strings.Contains(err.Error(), "diffuse setup") {
		t.Fatalf("a review must say how to install: %v", err)
	}
}

var errNotFound = errors.New("not found")

func TestSignInOutputIsShownCalmlyWithTheLinkAndCodeIntact(t *testing.T) {
	var out bytes.Buffer
	quote := &quoteWriter{term: ui.With(&out, false, false)}
	quote.Write([]byte("Opening browser to sign in…\nIf the browser didn't open, visit: https://claude.com/cai/oauth/authorize?code=true&state=abc\nPaste code here if prompted > "))
	quote.Flush()
	got := out.String()
	if strings.Contains(got, "Opening browser") || strings.Contains(got, "Paste code here") || !strings.Contains(got, "https://claude.com/cai/oauth/authorize?code=true&state=abc") || !strings.Contains(got, "Open this link to sign in") {
		t.Fatalf("got %q", got)
	}
	out.Reset()
	device := &quoteWriter{term: ui.With(&out, false, false)}
	device.Write([]byte("Enter this one-time code: ABCD-EFGH\n"))
	device.Flush()
	if !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("a device code must never be hidden: %q", out.String())
	}
}

func TestUpdateRepairsAnAgentThatLostItsHelper(t *testing.T) {
	isolatedHome(t)
	dir, _ := managed.Dir("codex")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("x"), 0o700)
	os.WriteFile(filepath.Join(dir, ".diffuse-version"), []byte(managed.Version("codex")+"\n"), 0o600)
	saveSettings(t, config.Settings{Kind: "codex"})
	if code, out, _ := invoke(t, "doctor"); code != 1 || !strings.Contains(out, "missing a file it needs; run 'diffuse update'") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := backend.Open(); err == nil || !strings.Contains(err.Error(), "diffuse update") {
		t.Fatalf("a review must refuse an incomplete agent: %v", err)
	}
	// update repairs only what it can see, so the agent must still read as installed.
	if managed.Installed("codex") == "" || managed.Current("codex") {
		t.Fatalf("an incomplete agent must be installed but not current, or update would skip it")
	}
}
