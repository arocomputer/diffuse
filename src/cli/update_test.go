package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/reviewer"
)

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
	if _, _, err := reviewer.Open(); err == nil || !strings.Contains(err.Error(), "diffuse update") {
		t.Fatalf("a review must refuse an incomplete agent: %v", err)
	}
	// update repairs only what it can see, so the agent must still read as installed.
	if managed.Installed("codex") == "" || managed.Current("codex") {
		t.Fatalf("an incomplete agent must be installed but not current, or update would skip it")
	}
}
