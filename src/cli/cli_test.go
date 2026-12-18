package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
)

// isolatedHome points configuration at an empty directory and keeps every test away
// from a prompt, so a developer's real ~/.diffuse or terminal never changes a test.
func isolatedHome(t *testing.T) {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	previous := term.Interactive
	term.Interactive = func() bool { return false }
	t.Cleanup(func() { term.Interactive = previous })
}

func invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := Main(args, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}

// An unknown command or flag exits 2 with a usage hint and prints nothing on stdout.
func TestUnknownCommandsAndFlagsExitTwoWithAUsageHint(t *testing.T) {
	isolatedHome(t)
	for _, test := range []struct {
		args []string
		hint string
	}{
		{[]string{"serve"}, "diffuse help"},
		{[]string{"version", "extra"}, "diffuse help"},
		{[]string{"review", "--rerun"}, "Usage of review"},
	} {
		code, out, diagnostic := invoke(t, test.args...)
		if code != 2 || out != "" || !strings.Contains(diagnostic, test.hint) {
			t.Fatalf("args %v: exit %d, stdout %q, stderr %q", test.args, code, out, diagnostic)
		}
	}
}

// fixture returns a Git repository with one committed file and a dirty edit.
func fixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = directory
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + directory, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("-c", "init.templateDir=", "init", "-q")
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "code.go")
	run("-c", "core.hooksPath="+os.DevNull, "commit", "-qm", "fixture")
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestThePrintedNameIsLowercase(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	for _, args := range [][]string{
		{"help"},
		{"setup"},
		{"setup", "--provider", "custom", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "fake"},
		{"doctor"},
		{"review", "--dry-run", "--working", "--base", "HEAD"},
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
}
