package manage

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

// isolatedHome points configuration at an empty directory and clears overrides so a
// developer's real ~/.diffuse or environment never changes a test.
func isolatedHome(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	t.Setenv("DIFFUSE_HOME", directory)
	// Tests never prompt, even when run from a terminal.
	previous := term.Interactive
	term.Interactive = func() bool { return false }
	t.Cleanup(func() { term.Interactive = previous })
	for _, name := range []string{"DIFFUSE_API_KEY"} {
		t.Setenv(name, "")
	}
	return directory
}

func invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := Run(args, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}

// saveSettings writes the reviewer config directly, for tests that need a setting
// (an agent stand-in, no sandbox) that `setup` would not produce.
func saveSettings(t *testing.T, s config.Settings) {
	t.Helper()
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, s); err != nil {
		t.Fatal(err)
	}
}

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
	for _, preset := range config.All() {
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
	path, _ := config.Path()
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

func TestSetupWritesTheReviewerThatReviewUsesWithoutFlags(t *testing.T) {
	directory := isolatedHome(t)
	var out, diagnostic bytes.Buffer
	if code := Run([]string{"setup", "--reviewer", "diffuse", "--provider", "custom", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local-model"}, &out, &diagnostic); code != 0 {
		t.Fatalf("setup: code %d, %q", code, diagnostic.String())
	}
	info, err := os.Stat(filepath.Join(directory, "config.toml"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config.toml: %v %v", info, err)
	}
	client, _, err := agents.Open()
	if err != nil {
		t.Fatal(err)
	}
	if reviewer := client.Profile(); reviewer.Model != "local-model" || reviewer.Endpoint != "http://127.0.0.1:9/v1/chat/completions" {
		t.Fatalf("reviewer = %+v", reviewer)
	}
}

func TestHostedReviewersNeedTheirKeyAndALocalServerDoesNot(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	if code, _, diagnostic := invoke(t, "setup", "--reviewer", "diffuse", "--provider", "anthropic", "--model", "some-model"); code != 0 {
		t.Fatalf("anthropic setup: %d %s", code, diagnostic)
	}
	if _, _, err := agents.Open(); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY is not set") {
		t.Fatalf("a missing key must fail before capture: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, profile, err := agents.Open(); err != nil || profile.Model != "some-model" || client.Profile().Endpoint != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("anthropic: %+v %v", client, err)
	}
	// A hosted OpenAI-style provider chosen through setup needs its key too...
	if code, _, _ := invoke(t, "setup", "--reviewer", "diffuse", "--provider", "openai"); code != 0 {
		t.Fatal("setup --provider openai failed")
	}
	if _, _, err := agents.Open(); err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY is not set") {
		t.Fatalf("a hosted provider without a key must fail early: %v", err)
	}
	// ...but a local server on a loopback address does not.
	if code, _, _ := invoke(t, "setup", "--reviewer", "diffuse", "--provider", "ollama", "--model", "qwen"); code != 0 {
		t.Fatal("setup --provider ollama failed")
	}
	if client, _, err := agents.Open(); err != nil || client.Profile().Endpoint != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Fatalf("ollama: %+v %v", client, err)
	}
}

func TestSignInOutputIsShownCalmlyWithTheLinkAndCodeIntact(t *testing.T) {
	var out bytes.Buffer
	quote := &quoteWriter{out: term.With(&out, false, false)}
	quote.Write([]byte("Opening browser to sign in…\nIf the browser didn't open, visit: https://claude.com/cai/oauth/authorize?code=true&state=abc\nPaste code here if prompted > "))
	quote.Flush()
	got := out.String()
	if strings.Contains(got, "Opening browser") || strings.Contains(got, "Paste code here") || !strings.Contains(got, "https://claude.com/cai/oauth/authorize?code=true&state=abc") || !strings.Contains(got, "Open this link to sign in") {
		t.Fatalf("got %q", got)
	}
	out.Reset()
	device := &quoteWriter{out: term.With(&out, false, false)}
	device.Write([]byte("Enter this one-time code: ABCD-EFGH\n"))
	device.Flush()
	if !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("a device code must never be hidden: %q", out.String())
	}
}
