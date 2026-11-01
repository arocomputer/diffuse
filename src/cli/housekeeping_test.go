package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// seed creates a Diffuse home with a config, a managed agent and a saved review.
func seed(t *testing.T) string {
	t.Helper()
	directory := isolatedHome(t)
	for name, size := range map[string]int{"config.toml": 10, "agents/claude/bin/claude": 3 << 20, "reviews/abc/one.json": 2048} {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestPathsShowsWhereThingsLiveAndHowBig(t *testing.T) {
	directory := seed(t)
	os.RemoveAll(filepath.Join(directory, "reviews"))
	code, out, _ := invoke(t, "paths")
	for _, want := range []string{directory, "agents", "3 MB", "not created yet", "config.toml"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("paths lacks %q (exit %d): %s", want, code, out)
		}
	}
	if code, _, _ := invoke(t, "paths", "extra"); code != 2 {
		t.Fatalf("paths takes no arguments, exit %d", code)
	}
}

func TestUninstallDryRunRemovesNothingAndDefaultKeepsConfigAndReviews(t *testing.T) {
	directory := seed(t)
	code, out, _ := invoke(t, "uninstall", "--dry-run")
	if code != 0 || !strings.Contains(out, "Dry run: nothing was removed") || !strings.Contains(out, "agents") || strings.Contains(out, "reviews") {
		t.Fatalf("dry run: %d %s", code, out)
	}
	if !exists(filepath.Join(directory, "agents")) {
		t.Fatal("a dry run removed something")
	}
	if code, out, _ := invoke(t, "uninstall", "--yes"); code != 0 || !strings.Contains(out, "Removed") {
		t.Fatalf("uninstall: %d %s", code, out)
	}
	if exists(filepath.Join(directory, "agents")) || !exists(filepath.Join(directory, "config.toml")) || !exists(filepath.Join(directory, "reviews")) {
		t.Fatal("the default must remove only the managed agents")
	}
	if code, out, _ := invoke(t, "uninstall", "--yes"); code != 0 || !strings.Contains(out, "Nothing to remove") {
		t.Fatalf("second run: %d %s", code, out)
	}
}

func TestUninstallAllRemovesEverythingAndTheEmptyHome(t *testing.T) {
	directory := seed(t)
	if code, _, _ := invoke(t, "uninstall", "--all", "--yes"); code != 0 {
		t.Fatal("uninstall --all failed")
	}
	if exists(directory) {
		t.Fatal("--all must leave nothing behind, including the empty home")
	}
}

func TestUninstallAsksUnlessToldAndRefusesDangerousHomes(t *testing.T) {
	directory := seed(t)
	if code, _, diagnostic := invoke(t, "uninstall"); code != 2 || !strings.Contains(diagnostic, "--yes") || !exists(filepath.Join(directory, "agents")) {
		t.Fatalf("not at a terminal and no --yes must refuse: %d %s", code, diagnostic)
	}
	previous, previousInput := interactive, input
	interactive = func() bool { return true }
	t.Cleanup(func() { interactive, input = previous, previousInput })
	input = strings.NewReader("n\n")
	if code, out, _ := invoke(t, "uninstall"); code != 0 || !strings.Contains(out, "Nothing was removed") || !exists(filepath.Join(directory, "agents")) {
		t.Fatalf("declining: %d %s", code, out)
	}
	input = strings.NewReader("y\n")
	if code, _, _ := invoke(t, "uninstall"); code != 0 || exists(filepath.Join(directory, "agents")) {
		t.Fatal("confirming must remove the agents")
	}
	// DIFFUSE_HOME pointed at the user's own home would turn --all into a disaster.
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("DIFFUSE_HOME", userHome)
	os.MkdirAll(filepath.Join(userHome, "agents"), 0o700)
	if code, _, diagnostic := invoke(t, "uninstall", "--all", "--yes"); code != 2 || !strings.Contains(diagnostic, "refusing") || !exists(filepath.Join(userHome, "agents")) {
		t.Fatalf("a home directory used as DIFFUSE_HOME must be refused: %d %s", code, diagnostic)
	}
}

func TestCompletionsCoverEveryCommandAndTheRealReviewFlags(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		code, out, _ := invoke(t, "completions", shell)
		if code != 0 {
			t.Fatalf("%s: exit %d", shell, code)
		}
		for _, c := range catalog {
			if !strings.Contains(out, c.name) {
				t.Errorf("%s completion lacks command %q", shell, c.name)
			}
		}
	}
	if code, _, _ := invoke(t, "completions", "powershell"); code != 2 {
		t.Fatal("an unsupported shell must exit 2")
	}
	// The completion list must match review's actual flags, so it cannot drift.
	var help bytes.Buffer
	flagSet := flag.NewFlagSet("review", flag.ContinueOnError)
	flagSet.SetOutput(&help)
	review([]string{"-h"}, &bytes.Buffer{}, &help)
	real := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^\s+-([a-z-]+)`).FindAllStringSubmatch(help.String(), -1) {
		real["--"+match[1]] = true
	}
	listed := map[string]bool{}
	for _, name := range reviewFlagNames {
		listed[name] = true
	}
	for name := range real {
		if !listed[name] {
			t.Errorf("review has %s but the completions do not", name)
		}
	}
	for name := range listed {
		if !real[name] {
			t.Errorf("the completions list %s but review has no such flag", name)
		}
	}
}
