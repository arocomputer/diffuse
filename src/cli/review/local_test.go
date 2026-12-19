package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestPersonalRulesAndFeedbackAreScopedAndReversible(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	dir := os.Getenv("DIFFUSE_HOME")
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Check error paths."), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	useAPI(t, provider(t, &calls, report.Finding{Path: "code.go", Line: 1, Title: "Missing guard", Body: "Unsafe input.", Evidence: "after"}).URL)
	code, out, diag := invoke(t, "review", "--working", "--format", "json")
	var first struct {
		ID string `json:"review_id"`
	}
	if code != 1 || json.Unmarshal([]byte(out), &first) != nil || first.ID == "" {
		t.Fatal(code, out, diag)
	}
	if code, _, err := invoke(t, "review", "feedback", first.ID, "1", "dismiss", "Validated at entry"); code != 0 {
		t.Fatal(err)
	}
	preview := func(args ...string) report.Request {
		code, out, err := invoke(t, append([]string{"review", "--working", "--format", "json", "--dry-run"}, args...)...)
		var dry struct{ Request report.Request }
		if code != 0 || json.Unmarshal([]byte(out), &dry) != nil {
			t.Fatal(code, err, out)
		}
		return dry.Request
	}
	if code, out, diag := invoke(t, "review", "--working", "--dry-run", "--recheck", first.ID); code != 0 || !strings.Contains(out, "Previously reported: 1") {
		t.Fatal(code, out, diag)
	}
	got := preview("--recheck", first.ID)
	if got.LocalRules != "Check error paths." || len(got.Feedback) != 1 || got.Feedback[0].Reason != "Validated at entry" || len(got.Reported) != 1 {
		t.Fatal(got)
	}
	if r := preview("--no-local"); r.LocalRules != "" || len(r.Feedback) != 0 {
		t.Fatal(r)
	}
	if r := preview("--recheck", first.ID, "--exclude-path", "code.go"); len(r.Feedback) != 0 || len(r.Reported) != 0 {
		t.Fatal(r)
	}
	if code, _, err := invoke(t, "review", "feedback", first.ID, "1", "clear"); code != 0 || len(preview().Feedback) != 0 {
		t.Fatal(err)
	}
}

func TestPersonalRulesRejectSymlinks(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	if err := os.Symlink(filepath.Join(t.TempDir(), "unrelated"), filepath.Join(os.Getenv("DIFFUSE_HOME"), "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if code, _, err := invoke(t, "review", "--working", "--dry-run"); code == 0 || !strings.Contains(err, "personal instructions") {
		t.Fatal(code, err)
	}
}
