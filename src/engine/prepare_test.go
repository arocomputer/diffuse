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
	prepared, err := Prepare(context.Background(), directory, Preparation{Capture: workspace.Options{Base: "HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("later mutation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if string(prepared.snapshot.Files["code.go"].Content) != "admitted\n" {
		t.Fatal("preparation did not freeze source")
	}
	for _, files := range []map[string]workspace.File{prepared.snapshot.Files, prepared.snapshot.BaseFiles} {
		if _, ok := files[".env"]; ok {
			t.Fatal("excluded source admitted")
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
}
