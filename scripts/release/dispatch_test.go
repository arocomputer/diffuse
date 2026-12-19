package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A rehearsal must never prepare a release PR or request a real tag.
func TestDryRunDispatch(t *testing.T) {
	dir := t.TempDir()
	script, err := filepath.Abs("release.sh")
	if err != nil {
		t.Fatal(err)
	}
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("git", `#!/bin/sh
case "$1" in
 rev-parse) if [ "$2" = --show-toplevel ]; then pwd; else echo commit; fi ;;
 branch) echo main ;;
 status|fetch) ;;
 show-ref) exit 1 ;;
 *) echo "$*" >> actions; exit 1 ;;
esac
`)
	write("gh", `#!/bin/sh
if [ "$1" = run ]; then echo 'completed success'; else echo "$*" >> actions; fi
`)
	run := func() error {
		cmd := exec.Command("/bin/sh", script, "--dry-run", "v0.1.0")
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin"}
		return cmd.Run()
	}
	write("CHANGELOG.md", "## Unreleased\nFirst release\n")
	actions := filepath.Join(dir, "actions")
	if err := run(); err == nil {
		t.Fatal("accepted an unprepared release")
	}
	if _, err := os.Stat(actions); !os.IsNotExist(err) {
		t.Fatal("attempted to prepare an unrequested release")
	}
	write("CHANGELOG.md", "## Unreleased\n\n## v0.1.0 · 2026-12-19\nFirst release\n")
	if err := run(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(actions)
	if err != nil || strings.TrimSpace(string(data)) != "workflow run release.yml --ref main -f tag=v0.1.0 -f commit=commit -f dry_run=true" {
		t.Fatalf("unexpected dispatch %q: %v", data, err)
	}
}
