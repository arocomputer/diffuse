package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
)

// isolatedHome points configuration at an empty directory and clears overrides so a
// developer's real ~/.diffuse or environment never changes a test.
func isolatedHome(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	t.Setenv("DIFFUSE_HOME", directory)
	for _, name := range []string{"DIFFUSE_PROFILE", "DIFFUSE_ENDPOINT", "DIFFUSE_MODEL", "DIFFUSE_API_KEY"} {
		t.Setenv(name, "")
	}
	return directory
}

func TestReviewValidatesProfileBeforeCapturingSource(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{}, {"--endpoint", "http://unsafe.example/chat", "--model", "model"}, {"--endpoint", "https://model.example/chat"}, {"--include-untracked"}, {"--format", "yaml"}, {"--unknown"}, {"--profile", "missing"}, {"--max-requests", "-1"}} {
		var out, diagnostic bytes.Buffer
		if code := review(args, &out, &diagnostic); code != 2 || out.Len() != 0 || strings.Contains(diagnostic.String(), "preparation failed") {
			t.Fatalf("args %v: code %d, diagnostic %q", args, code, diagnostic.String())
		}
	}
	var out, diagnostic bytes.Buffer
	if review(nil, &out, &diagnostic); !strings.Contains(diagnostic.String(), "diffuse init") {
		t.Fatalf("a missing profile should point at init: %q", diagnostic.String())
	}
}

func TestInitWritesAProfileThatReviewResolvesWithoutFlags(t *testing.T) {
	directory := isolatedHome(t)
	var out, diagnostic bytes.Buffer
	if code := run([]string{"init", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local-model"}, &out, &diagnostic); code != 0 {
		t.Fatalf("init: code %d, %q", code, diagnostic.String())
	}
	info, err := os.Stat(filepath.Join(directory, "config.toml"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config.toml: %v %v", info, err)
	}
	client, _, err := newInvestigator(config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if profile := client.Profile(); profile.Model != "local-model" || profile.Endpoint != "http://127.0.0.1:9/v1/chat/completions" {
		t.Fatalf("profile = %+v", profile)
	}
	t.Setenv("DIFFUSE_MODEL", "env-model")
	if client, _, err = newInvestigator(config.Overrides{}); err != nil || client.Profile().Model != "env-model" {
		t.Fatalf("environment override not applied: %v", err)
	}
}

func TestInitPromptsForMissingAnswersAndRejectsUnsafeEndpoints(t *testing.T) {
	isolatedHome(t)
	input = strings.NewReader("http://unsafe.example/v1/chat/completions\nm\n")
	t.Cleanup(func() { input = os.Stdin })
	var out, diagnostic bytes.Buffer
	if code := run([]string{"init"}, &out, &diagnostic); code != 2 || out.Len() != 0 {
		t.Fatalf("code %d, %q", code, diagnostic.String())
	}
	path, _ := config.Path()
	if _, err := os.Stat(path); err == nil {
		t.Fatal("wrote a configuration with an unusable endpoint")
	}
	input = strings.NewReader("https://model.example/v1/chat/completions\nm\n")
	if code := run([]string{"init", "--name", "cloud", "--api-key-env", "MY_KEY"}, &out, &diagnostic); code != 0 {
		t.Fatalf("prompted init: code %d, %q", code, diagnostic.String())
	}
}

func TestSettingsGetSetUnsetAndPath(t *testing.T) {
	directory := isolatedHome(t)
	call := func(args ...string) (int, string) {
		var out, diagnostic bytes.Buffer
		return settingsCommand(args, &out, &diagnostic), out.String()
	}
	if code, out := call("path"); code != 0 || strings.TrimSpace(out) != filepath.Join(directory, "config.toml") {
		t.Fatalf("path: %d %q", code, out)
	}
	if code, _ := call("set", "profile.a.model", "m"); code != 0 {
		t.Fatal("set failed")
	}
	if code, out := call("get", "profile.a.model"); code != 0 || strings.TrimSpace(out) != "m" {
		t.Fatalf("get: %d %q", code, out)
	}
	if code, _ := call("get", "profile.a.endpoint"); code != 1 {
		t.Fatalf("unset key exit = %d, want 1", code)
	}
	if code, _ := call("set", "profile.a.nope", "x"); code != 2 {
		t.Fatalf("unknown field exit = %d, want 2", code)
	}
	if code, _ := call("unset", "profile.a"); code != 0 {
		t.Fatal("unset profile failed")
	}
	if code, _ := call(); code != 2 {
		t.Fatal("bare settings should print usage")
	}
}

func TestReviewExitDistinguishesFindingsAndIncompleteExecution(t *testing.T) {
	for _, test := range []struct {
		outcome  core.Outcome
		findings int
		code     int
	}{{core.Completed, 0, 0}, {core.Completed, 1, 1}, {core.Partial, 0, 4}, {core.Partial, 1, 4}, {core.Failed, 0, 3}, {core.Cancelled, 0, 130}} {
		if code := reviewExit(core.ReviewReport{Outcome: test.outcome, Findings: make([]core.Finding, test.findings)}); code != test.code {
			t.Fatal("incorrect exit contract", test, code)
		}
	}
}

func TestReviewTextEscapesModelControlsAndRetainsCapturedEvidence(t *testing.T) {
	var out bytes.Buffer
	result := engine.ReviewResult{}
	result.Report = core.ReviewReport{Outcome: core.Partial, Reason: "Source excluded", Findings: []core.Finding{{Path: "a.go", Line: 2, Title: "bad\x1b[2J", Body: "impact\nforged status", Evidence: "captured\r"}}}
	if err := renderReview(&out, result, "text"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), `captured\r`) || !strings.Contains(out.String(), "partial") {
		t.Fatal("unsafe or misleading text", out.String())
	}
}

func TestTerminalTextKeepsPrintableUnicodeAndEscapesUnsafeContent(t *testing.T) {
	for input, want := range map[string]string{
		"naïve 日本語":   "naïve 日本語",
		"a\\b":        `a\\b`,
		"x\u202ey":    "x\\u202ey",
		"x\u200by":    "x\\u200by",
		"a\x1b[2Jb":   `a\x1b[2Jb`,
		"bad\xffbyte": `bad\xffbyte`,
	} {
		if got := terminalText(input); got != want {
			t.Errorf("terminalText(%q) = %q, want %q", input, got, want)
		}
	}
}
