package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

// preparationFixture creates remote-free dirty input, including a withheld secret.
func preparationFixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = directory
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git: %v: %s", err, out)
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGit("-c", "init.templateDir=", "init", "-q")
	write("code.go", "before\n")
	write(".env", "old secret\n")
	runGit("add", "code.go", ".env")
	runGit("-c", "core.hooksPath="+os.DevNull, "commit", "-qm", "fixture")
	write("code.go", "admitted\n")
	write(".env", "new secret\n")
	return directory
}

func TestPreparationFreezesAdmittedSourceAndValidatesCoverage(t *testing.T) {
	directory := preparationFixture(t)
	prepared, err := Prepare(context.Background(), directory, Preparation{Parent: t.TempDir(), Capture: workspace.Options{Base: "HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := prepared.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("later mutation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(prepared.Directory(), "head/code.go"))
	if err != nil || string(data) != "admitted\n" {
		t.Fatal("preparation did not freeze source", err)
	}
	for _, side := range []string{"head", "base"} {
		if _, err := os.Stat(filepath.Join(prepared.Directory(), side, ".env")); !os.IsNotExist(err) {
			t.Fatal("excluded source materialized", err)
		}
	}
	r := prepared.Request()
	if len(r.ExcludedFiles) != 1 || r.ExcludedFiles[0] != ".env" {
		t.Fatal("missing exclusion coverage")
	}
	r.ExcludedFiles[0] = "mutated"
	if prepared.Request().ExcludedFiles[0] != ".env" {
		t.Fatal("request aliases trusted input")
	}
	report := core.ReviewReport{Identity: r.Identity, Outcome: core.Partial, Reason: "Source excluded", ReviewedFiles: []string{"code.go"}}
	if err := prepared.Validate(report); err != nil {
		t.Fatal(err)
	}
	report.Outcome = core.Completed
	if err := prepared.Validate(report); err == nil {
		t.Fatal("excluded coverage claimed complete")
	}
	report.Outcome = core.Partial
	if err := os.Remove(filepath.Join(prepared.Directory(), "head/code.go")); err != nil {
		t.Fatal(err)
	}
	if err := prepared.Validate(report); err == nil {
		t.Fatal("accepted report after artifact tampering")
	}
}
