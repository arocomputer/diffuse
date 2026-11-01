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

func TestDoctorSaysWhenTheManagedAgentIsNotInstalled(t *testing.T) {
	isolatedHome(t)
	saveSettings(t, store.Settings{Kind: "claude"})
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "ok reviewer  claude\n") || !strings.Contains(out, "FAIL installed  Claude Code is not installed; run 'diffuse setup'") || strings.Contains(out, "starts in the sandbox") || !strings.Contains(out, "Something needs attention") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := agents.Open(); err == nil || !strings.Contains(err.Error(), "diffuse setup") {
		t.Fatalf("a review must say how to install: %v", err)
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
