package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/store"
)

// isolatedHome points configuration at an empty directory and clears overrides so a
// developer's real ~/.diffuse or environment never changes a test.
func isolatedHome(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	t.Setenv("DIFFUSE_HOME", directory)
	// Tests never prompt, even when run from a terminal.
	previous := interactive
	interactive = func() bool { return false }
	t.Cleanup(func() { interactive = previous })
	for _, name := range []string{"DIFFUSE_API_KEY"} {
		t.Setenv(name, "")
	}
	return directory
}

func TestReviewValidatesProfileBeforeCapturingSource(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{}, {"--include-untracked"}, {"--format", "yaml"}, {"--unknown"}, {"--dry-run", "--publish"}} {
		var out, diagnostic bytes.Buffer
		if code := review(args, &out, &diagnostic); code != 2 || out.Len() != 0 || strings.Contains(diagnostic.String(), "preparation failed") {
			t.Fatalf("args %v: code %d, diagnostic %q", args, code, diagnostic.String())
		}
	}
	var out, diagnostic bytes.Buffer
	if review(nil, &out, &diagnostic); !strings.Contains(diagnostic.String(), "diffuse setup") {
		t.Fatalf("a missing profile should point at setup: %q", diagnostic.String())
	}
}

func TestSetupWritesTheReviewerThatReviewUsesWithoutFlags(t *testing.T) {
	directory := isolatedHome(t)
	var out, diagnostic bytes.Buffer
	if code := run([]string{"setup", "--reviewer", "diffuse", "--provider", "custom", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local-model"}, &out, &diagnostic); code != 0 {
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

func TestReviewExitDistinguishesFindingsAndIncompleteExecution(t *testing.T) {
	for _, test := range []struct {
		outcome  engine.Outcome
		findings int
		code     int
	}{{engine.Completed, 0, 0}, {engine.Completed, 1, 1}, {engine.Partial, 0, 4}, {engine.Partial, 1, 4}, {engine.Failed, 0, 3}, {engine.Cancelled, 0, 130}} {
		if code := reviewExit(engine.ReviewReport{Outcome: test.outcome, Findings: make([]engine.Finding, test.findings)}); code != test.code {
			t.Fatal("incorrect exit contract", test, code)
		}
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
		"\tx\ty":      "    x    y",
	} {
		if got := terminalText(input); got != want {
			t.Errorf("terminalText(%q) = %q, want %q", input, got, want)
		}
	}
}

// saveSettings writes the reviewer config directly, for tests that need a setting
// (an agent stand-in, no sandbox) that `setup` would not produce.
func saveSettings(t *testing.T, s store.Settings) {
	t.Helper()
	path, err := store.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(path, s); err != nil {
		t.Fatal(err)
	}
}
