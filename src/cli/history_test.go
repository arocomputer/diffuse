package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/records"
)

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

// provider answers every review with a completed, finding-free report bound to the
// captured request, counting how many model requests it served.
func provider(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		var input struct {
			Request core.ReviewRequest `json:"request"`
		}
		if json.Unmarshal(data, &payload) != nil || len(payload.Messages) < 2 || json.Unmarshal([]byte(payload.Messages[1].Content), &input) != nil {
			t.Error("unexpected provider payload")
			w.WriteHeader(500)
			return
		}
		report, _ := json.Marshal(core.ReviewReport{Identity: input.Request.Identity, Outcome: core.Completed, ReviewedFiles: input.Request.ChangedFiles})
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(report)}}}})
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server
}

func invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := run(args, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}

func TestReviewSavesReusesAndReopensLocalHistory(t *testing.T) {
	isolatedHome(t)
	var calls atomic.Int32
	server := provider(t, &calls)
	t.Chdir(fixture(t))
	if code, _, diagnostic := invoke(t, "init", "--endpoint", server.URL+"/v1/chat/completions", "--model", "fake"); code != 0 {
		t.Fatalf("init: %d %s", code, diagnostic)
	}
	review := []string{"review", "--working", "--base", "HEAD", "--format", "json"}
	code, out, diagnostic := invoke(t, review...)
	var first struct {
		ReviewID string            `json:"review_id"`
		Report   core.ReviewReport `json:"report"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &first) != nil || first.ReviewID == "" || first.Report.Outcome != core.Completed || calls.Load() != 1 {
		t.Fatalf("first review: code %d, calls %d, %s %s", code, calls.Load(), out, diagnostic)
	}
	if code, _, diagnostic = invoke(t, review...); code != 0 || calls.Load() != 1 || !strings.Contains(diagnostic, "saved result") {
		t.Fatalf("identical input must reuse the saved result: code %d, calls %d, %s", code, calls.Load(), diagnostic)
	}
	if code, _, _ = invoke(t, append(review, "--rerun")...); code != 0 || calls.Load() != 2 {
		t.Fatalf("--rerun must call the model again: code %d, calls %d", code, calls.Load())
	}
	if code, out, _ = invoke(t, "review", "status", "--commit", first.Report.Identity.HeadSHA[:8], "--format", "json"); code != 0 || !strings.Contains(out, `"state":"completed"`) || strings.Contains(out, "evidence") {
		t.Fatalf("status: %d %s", code, out)
	}
	if code, out, _ = invoke(t, "review", "status", first.ReviewID[:6]); code != 0 || !strings.Contains(out, first.ReviewID) {
		t.Fatalf("status by prefix: %d %s", code, out)
	}
	if code, out, _ = invoke(t, "review", "show", "--format", "json"); code != 0 || !strings.Contains(out, `"outcome":"completed"`) {
		t.Fatalf("show latest for HEAD: %d %s", code, out)
	}
	if code, out, _ = invoke(t, "review", "list"); code != 0 || !strings.Contains(out, first.ReviewID) {
		t.Fatalf("list: %d %s", code, out)
	}
	if code, _, _ = invoke(t, "review", "status", "--commit", "ffffffff"); code != 1 {
		t.Fatalf("unknown commit exit = %d, want 1", code)
	}
	if code, out, _ = invoke(t, "review", "prune", "--keep", "0"); code != 0 || !strings.Contains(out, "Removed 1") {
		t.Fatalf("prune: %d %s", code, out)
	}
	if code, _, _ = invoke(t, "review", "status"); code != 1 {
		t.Fatalf("status after prune = %d, want 1", code)
	}
}

func TestStatusExitCodesFollowRecordState(t *testing.T) {
	for state, want := range map[string]int{"completed": 0, "running": 3, "partial": 4, "failed": 4, "cancelled": 5, "interrupted": 5} {
		if got := statusExit(records.State(state)); got != want {
			t.Errorf("%s: exit %d, want %d", state, got, want)
		}
	}
}

func TestReviewWithAnExternalAgentProfileRunsEndToEnd(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	agent := `test "$(cat head/code.go)" = after && printf '%s' '{"outcome":"completed","reviewed_files":["code.go"],"reason":"","findings":[{"path":"code.go","line":1,"title":"Changed","body":"Why it matters","evidence":"after"}]}'`
	command, _ := json.Marshal([]string{"sh", "-c", agent})
	if code, _, diagnostic := invoke(t, "init", "--kind", "command", "--name", "agent", "--command", string(command), "--sandbox", "none"); code != 0 {
		t.Fatalf("init: %d %s", code, diagnostic)
	}
	code, out, diagnostic := invoke(t, "review", "--working", "--base", "HEAD", "--format", "json")
	var result struct {
		Report core.ReviewReport `json:"report"`
	}
	if code != 1 || json.Unmarshal([]byte(out), &result) != nil || result.Report.Outcome != core.Completed || len(result.Report.Findings) != 1 || !strings.Contains(diagnostic, "Review agent: command-agent-v1") {
		t.Fatalf("code %d, report %+v, diagnostic %q", code, result.Report, diagnostic)
	}
	if code, out, _ = invoke(t, "review", "show"); code != 0 || !strings.Contains(out, "Changed") {
		t.Fatalf("show: %d %s", code, out)
	}
}

func TestInitRejectsIncompleteAgentProfiles(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{"init", "--kind", "command"}, {"init", "--kind", "command", "--command", "not json"}, {"init", "--kind", "claude", "--endpoint", "https://x.example/chat"}, {"init", "--kind", "quantum"}} {
		if code, _, _ := invoke(t, args...); code != 2 {
			t.Errorf("args %v: code %d, want 2", args, code)
		}
	}
	if code, _, _ := invoke(t, "login", "missing"); code != 2 {
		t.Errorf("login of an unknown profile: %d", code)
	}
}
