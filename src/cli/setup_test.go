package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/providers"
	"github.com/arocomputer/diffuse/src/reviewer"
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
	if client, profile, err := reviewer.Open(); err != nil || profile.Kind != "anthropic" || client.Profile().Adapter != "messages-v1" {
		t.Fatalf("the written profile must be the default and usable: %v", err)
	}
	if code, _, _ := invoke(t, "setup", "--reviewer", "api", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local"); code != 0 {
		t.Fatalf("api reviewer: %d", code)
	}
	if _, profile, _ := reviewer.Open(); profile.Kind != "api" {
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
		profile, err := reviewer.Resolve()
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
	if _, err := reviewer.Resolve(); err == nil {
		t.Fatalf("a rejected setup left a reviewer behind (config at %s)", path)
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
	invoke(t, "setup", "--reviewer", "api", "--endpoint", "http://127.0.0.1:9/x", "--model", "m")
	saveSettings(t, config.Settings{Kind: "claude"})
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "FAIL installed  Claude Code is not installed; run 'diffuse setup'") || strings.Contains(out, "starts in the sandbox") || !strings.Contains(out, "Something needs attention") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := reviewer.Open(); err == nil || !strings.Contains(err.Error(), "diffuse setup") {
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
