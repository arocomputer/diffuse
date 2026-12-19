package manage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
)

func seed(t *testing.T) string {
	t.Helper()
	directory := isolatedHome(t)
	for name, size := range map[string]int{"config.json": 10, "sessions/abc/one.json": 2048} {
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

func TestUninstallRequiresExplicitScope(t *testing.T) {
	directory := seed(t)
	code, out, _ := invoke(t, "uninstall", "--dry-run")
	if code != 0 || !strings.Contains(out, "Dry run: nothing was removed") || !strings.Contains(out, "sessions") {
		t.Fatalf("preview: %d %s", code, out)
	}
	if code, _, _ := invoke(t, "uninstall", "--yes"); code != 2 || !exists(filepath.Join(directory, "sessions")) {
		t.Fatal("uninstall needs --all before deleting history")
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
	if code, _, diagnostic := invoke(t, "uninstall", "--all"); code != 2 || !strings.Contains(diagnostic, "--yes") || !exists(filepath.Join(directory, "sessions")) {
		t.Fatalf("not at a terminal and no --yes must refuse: %d %s", code, diagnostic)
	}
	previous, previousInput := term.Interactive, term.Input
	term.Interactive = func() bool { return true }
	t.Cleanup(func() { term.Interactive, term.Input = previous, previousInput })
	term.Input = strings.NewReader("n\n")
	if code, out, _ := invoke(t, "uninstall", "--all"); code != 0 || !strings.Contains(out, "Nothing was removed") || !exists(filepath.Join(directory, "sessions")) {
		t.Fatalf("declining: %d %s", code, out)
	}
	term.Input = strings.NewReader("y\n")
	if code, _, _ := invoke(t, "uninstall", "--all"); code != 0 || exists(filepath.Join(directory, "sessions")) {
		t.Fatal("confirming must remove the reviews")
	}
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("DIFFUSE_HOME", userHome)
	os.MkdirAll(filepath.Join(userHome, "sessions"), 0o700)
	if code, _, diagnostic := invoke(t, "uninstall", "--all", "--yes"); code != 2 || !strings.Contains(diagnostic, "refusing") || !exists(filepath.Join(userHome, "sessions")) {
		t.Fatalf("a home directory used as DIFFUSE_HOME must be refused: %d %s", code, diagnostic)
	}
}

func TestUninstallLeavesUnrelatedFilesInPlace(t *testing.T) {
	dir := seed(t)
	other := filepath.Join(dir, "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := invoke(t, "uninstall", "--all", "--yes"); code != 0 || !exists(other) {
		t.Fatal("uninstall must leave unrelated entries alone")
	}
}
