package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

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
	prepared, err := Prepare(context.Background(), directory, Preparation{Capture: capture.Options{Base: "HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("later mutation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if string(prepared.snapshot.Files["code.go"].Content) != "admitted\n" {
		t.Fatal("preparation did not freeze source")
	}
	for _, files := range []map[string]capture.File{prepared.snapshot.Files, prepared.snapshot.BaseFiles} {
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
	rep := report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "Source excluded", ReviewedFiles: []string{"code.go"}}
	if err := prepared.Validate(rep); err != nil {
		t.Fatal(err)
	}
	rep.Outcome = report.Completed
	if err := prepared.Validate(rep); err == nil {
		t.Fatal("excluded coverage claimed complete")
	}
}

func TestSupportingLineMustExistOnAdmittedHead(t *testing.T) {
	prepared, err := Prepare(t.Context(), preparationFixture(t), Preparation{Capture: capture.Options{Base: "HEAD"}})
	if err != nil {
		t.Fatal(err)
	}
	r := prepared.Request()
	f := report.Finding{Path: "code.go", Line: 1, Title: "Bug", Body: "Trigger", Support: report.Citation{Path: "caller.go", Line: 1}}
	for _, line := range r.Lines {
		if !line.Removed {
			f.Evidence = line.Text
		}
	}
	rep := report.Report{Identity: r.Identity, Outcome: report.Partial, Reason: "Withheld files", ReviewedFiles: []string{"code.go"}, Findings: []report.Finding{f}}
	if prepared.Validate(rep) == nil {
		t.Fatal("accepted an absent caller")
	}
	prepared.snapshot.Files["caller.go"] = capture.File{Content: []byte(" \t\n")}
	if prepared.Validate(rep) == nil {
		t.Fatal("accepted a blank line as evidence of a caller")
	}
	prepared.snapshot.Files["caller.go"] = capture.File{Content: []byte(`package p
import "fmt"
//line generated.go:110
func run() {
// call()
fmt.Println(call())
}
`)}
	for _, line := range []int{1, 2, 4, 5, 7} {
		rep.Findings[0].Support.Line = line
		if prepared.Validate(rep) == nil {
			t.Fatalf("accepted caller citation on line %d", line)
		}
	}
	rep.Findings[0].Support.Line = 6
	if err := prepared.Validate(rep); err != nil {
		t.Fatal(err)
	}
	rep.Findings[0].Support.Line = 8
	if prepared.Validate(rep) == nil {
		t.Fatal("trailing newline counted as another source line")
	}
}

func TestReportedListIsDataBesideTheInstructions(t *testing.T) {
	directory := preparationFixture(t)
	prepared, err := Prepare(context.Background(), directory, Preparation{
		Capture:      capture.Options{Base: "HEAD"},
		Instructions: "focus",
		Reported: []PriorFinding{
			{Path: "code.go", Text: "code.go:1 Old defect"},
			{Path: ".env", Text: ".env:1 Old secret"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := prepared.Request(); r.Instructions != "focus" || len(r.Reported) != 1 || r.Reported[0] != "code.go:1 Old defect" {
		t.Fatalf("instructions %q, reported %v", r.Instructions, r.Reported)
	}
	for name, reported := range map[string][]PriorFinding{
		"control":  {{Text: "code.go:1 Old\ndefect"}},
		"invalid":  {{Text: "code.go:1 \xff"}},
		"too long": {{Text: strings.Repeat("x", MaxReported/2)}, {Text: strings.Repeat("y", MaxReported/2+1)}},
	} {
		if _, err := Prepare(context.Background(), directory, Preparation{Capture: capture.Options{Base: "HEAD"}, Reported: reported}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
