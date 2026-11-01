package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/backend"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/ui"
)

func TestSetupWritesAnAPIReviewerWithoutPrompting(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	code, out, diagnostic := invoke(t, "setup", "--reviewer", "anthropic", "--model", "some-model")
	if code != 0 || !strings.Contains(out, "ok Ready  Anthropic API, model some-model") || !strings.Contains(out, "warn ANTHROPIC_API_KEY is not set") || !strings.Contains(out, "diffuse review --dry-run") {
		t.Fatalf("anthropic: %d %q %q", code, out, diagnostic)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, profile, err := backend.Open(""); err != nil || profile.Kind != "anthropic" || client.Profile().Adapter != "messages-v1" {
		t.Fatalf("the written profile must be the default and usable: %v", err)
	}
	if code, _, _ := invoke(t, "setup", "--reviewer", "api", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local"); code != 0 {
		t.Fatalf("api reviewer: %d", code)
	}
	if _, profile, _ := backend.Open(""); profile.Kind != "api" {
		t.Fatalf("setup must replace the default reviewer: %+v", profile)
	}
}

func TestSetupRejectsIncompleteOrUnknownChoicesWithoutWriting(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{}, {"--reviewer", "gpt"}, {"--reviewer", "anthropic"}, {"--reviewer", "api", "--model", "m"}, {"--reviewer", "api", "--endpoint", "http://unsafe.example/x", "--model", "m"}, {"stray"}} {
		if code, _, _ := invoke(t, append([]string{"setup"}, args...)...); code != 2 {
			t.Errorf("setup %v: exit %d, want 2", args, code)
		}
	}
	path, _ := config.Path()
	if _, err := backendResolve(); err == nil {
		t.Fatalf("a rejected setup left a reviewer behind (config at %s)", path)
	}
}

func backendResolve() (config.Profile, error) {
	_, profile, err := backend.Resolve("")
	return profile, err
}

func TestTheMenuMarksWhatTheMachineHasAndRepeatsUntilValid(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "x")
	previous := lookPath
	lookPath = func(name string) (string, error) {
		if name == "claude" {
			return "/usr/bin/claude", nil
		}
		return "", errNotFound
	}
	t.Cleanup(func() { lookPath = previous })
	answers := []string{"9", "x", "4"}
	ask := func(string) string { a := answers[0]; answers = answers[1:]; return a }
	var shown bytes.Buffer
	if got := chooseReviewer(ui.With(&shown, false, false), ask); got != "openai" {
		t.Fatalf("picked %q", got)
	}
	menu := shown.String()
	if !strings.Contains(menu, "yours is left alone") || !strings.Contains(menu, "OPENAI_API_KEY found") || strings.Contains(menu, "ANTHROPIC_API_KEY found") || strings.Count(menu, "Please enter 1 to 5") != 2 {
		t.Fatalf("menu = %q", menu)
	}
	if got := chooseReviewer(ui.With(&shown, false, false), func(string) string { return "" }); got != "claude" {
		t.Fatalf("the default must be Claude Code, got %q", got)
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
	invoke(t, "init", "--kind", "claude")
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "FAIL installed  Claude Code is not installed; run 'diffuse setup'") || strings.Contains(out, "starts in the sandbox") || !strings.Contains(out, "Something needs attention") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := backend.Open(""); err == nil || !strings.Contains(err.Error(), "diffuse setup") {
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
