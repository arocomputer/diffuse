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

	"github.com/arocomputer/diffuse/src/backend"
	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/records"
)

// fixture returns a Git repository with one committed file and a dirty edit.
func fixture(t *testing.T) string {
	t.Helper()
	return fixtureIn(t, t.TempDir())
}

// fixtureIn builds the fixture repository inside an existing empty directory.
func fixtureIn(t *testing.T, directory string) string {
	t.Helper()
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
func provider(t *testing.T, calls *atomic.Int32, findings ...core.Finding) *httptest.Server {
	t.Helper()
	return providerSequence(t, calls, func(int32) []core.Finding { return findings })
}

// providerSequence lets the test choose the findings returned by the nth request.
func providerSequence(t *testing.T, calls *atomic.Int32, findings func(call int32) []core.Finding) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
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
		report, _ := json.Marshal(core.ReviewReport{Identity: input.Request.Identity, Outcome: core.Completed, ReviewedFiles: input.Request.ChangedFiles, Findings: append([]core.Finding{}, findings(call)...)})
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

func TestReviewSavesAndReopensLocalHistory(t *testing.T) {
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
	// A review always runs; the same input and profile overwrite one record.
	if code, _, _ = invoke(t, review...); code != 0 || calls.Load() != 2 {
		t.Fatalf("a second review must call the model again: code %d, calls %d", code, calls.Load())
	}
	if code, out, _ = invoke(t, "review", "list"); code != 0 || strings.Count(out, first.ReviewID) != 1 {
		t.Fatalf("one input and profile should keep one record: %d %s", code, out)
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
	if code != 1 || json.Unmarshal([]byte(out), &result) != nil || result.Report.Outcome != core.Completed || len(result.Report.Findings) != 1 || !strings.Contains(diagnostic, "Reviewing with command-agent-v1") {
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

func TestReviewPublishPostsOnceToThePullRequest(t *testing.T) {
	isolatedHome(t)
	var calls atomic.Int32
	model := provider(t, &calls, core.Finding{Path: "code.go", Line: 1, Title: "Defect", Body: "Why", Evidence: "after"})
	directory := fixture(t)
	t.Chdir(directory)
	head, err := exec.Command("git", "-C", directory, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	var posted []string
	var bodies []string
	githubAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			list := make([]map[string]string, 0)
			for _, body := range bodies {
				list = append(list, map[string]string{"body": body})
			}
			json.NewEncoder(w).Encode(list)
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body struct {
			Body string `json:"body"`
		}
		json.Unmarshal(data, &body)
		posted = append(posted, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/reviews") {
			bodies = append(bodies, body.Body)
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("{}"))
	}))
	t.Cleanup(githubAPI.Close)
	if code, _, diagnostic := invoke(t, "init", "--endpoint", model.URL+"/v1/chat/completions", "--model", "fake"); code != 0 {
		t.Fatalf("init: %d %s", code, diagnostic)
	}
	review := []string{"review", "--working", "--base", "HEAD", "--publish"}
	for _, key := range []string{"GITHUB_TOKEN", "GITHUB_REPOSITORY", "GITHUB_EVENT_PATH", "GITHUB_API_URL", "DIFFUSE_GITHUB_PR", "DIFFUSE_GITHUB_SHA"} {
		t.Setenv(key, "")
	}
	if code, _, diagnostic := invoke(t, review...); code != 2 || calls.Load() != 0 || !strings.Contains(diagnostic, "--publish:") {
		t.Fatalf("a missing pull request context must fail before any model request: %d %d %s", code, calls.Load(), diagnostic)
	}
	for key, value := range map[string]string{"GITHUB_TOKEN": "token", "GITHUB_REPOSITORY": "o/r", "DIFFUSE_GITHUB_PR": "9", "DIFFUSE_GITHUB_SHA": strings.TrimSpace(string(head)), "GITHUB_API_URL": githubAPI.URL} {
		t.Setenv(key, value)
	}
	if code, _, diagnostic := invoke(t, review...); code != 1 || !strings.Contains(diagnostic, "Published to o/r#9: 1 inline") || strings.Join(posted, ",") != "/repos/o/r/pulls/9/reviews,/repos/o/r/check-runs" {
		t.Fatalf("first publish: %d %v %s", code, posted, diagnostic)
	}
	if code, _, diagnostic := invoke(t, review...); code != 1 || !strings.Contains(diagnostic, "already posted") || len(posted) != 2 {
		t.Fatalf("a re-run of the same job must post nothing new: %d %v %s", code, posted, diagnostic)
	}
	t.Setenv("DIFFUSE_GITHUB_SHA", strings.Repeat("a", 40))
	if code, _, diagnostic := invoke(t, review...); code != 3 || !strings.Contains(diagnostic, "not the pull request head") {
		t.Fatalf("a stale head must not publish: %d %s", code, diagnostic)
	}
}

func TestInstructionsReachTheModel(t *testing.T) {
	isolatedHome(t)
	var calls atomic.Int32
	var seen atomic.Value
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
			t.Error("unexpected payload")
			return
		}
		seen.Store(input.Request.Instructions)
		report, _ := json.Marshal(core.ReviewReport{Identity: input.Request.Identity, Outcome: core.Completed, ReviewedFiles: input.Request.ChangedFiles, Findings: []core.Finding{}})
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(report)}}}})
		w.Write(body)
	}))
	t.Cleanup(server.Close)
	t.Chdir(fixture(t))
	if code, _, diagnostic := invoke(t, "init", "--endpoint", server.URL+"/v1/chat/completions", "--model", "fake"); code != 0 {
		t.Fatalf("init: %d %s", code, diagnostic)
	}
	base := []string{"review", "--working", "--base", "HEAD"}
	if code, _, diagnostic := invoke(t, append(base, "--instructions", "focus on error handling")...); code != 0 || seen.Load() != "focus on error handling" || !strings.Contains(diagnostic, "Instructions: focus on error handling") {
		t.Fatalf("code %d, model saw %v, %s", code, seen.Load(), diagnostic)
	}
	if invoke(t, append(base, "--instructions", "focus on security")...); calls.Load() != 2 || seen.Load() != "focus on security" {
		t.Fatalf("different instructions must reach the model: %d calls", calls.Load())
	}
	if invoke(t, base...); calls.Load() != 3 || seen.Load() != "" {
		t.Fatalf("no instructions must reach the model as none: %d calls", calls.Load())
	}
	if code, _, _ := invoke(t, append(base, "--instructions", strings.Repeat("x", 4001))...); code != 2 || calls.Load() != 3 {
		t.Fatalf("oversized instructions: code %d", code)
	}
}

func TestHostedProfilesNeedTheirKeyAndALocalServerDoesNot(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	if code, _, diagnostic := invoke(t, "init", "--kind", "anthropic", "--model", "some-model"); code != 0 {
		t.Fatalf("anthropic init: %d %s", code, diagnostic)
	}
	if _, _, err := backend.Open(""); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY is not set") {
		t.Fatalf("a missing key must fail before capture: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, profile, err := backend.Open(""); err != nil || profile.Model != "some-model" || client.Profile().Endpoint != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("anthropic: %+v %v", client, err)
	}
	// A hosted OpenAI-style provider chosen through setup needs its key too...
	if code, _, _ := invoke(t, "setup", "--reviewer", "openai"); code != 0 {
		t.Fatal("setup --reviewer openai failed")
	}
	if _, _, err := backend.Open(""); err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY is not set") {
		t.Fatalf("a hosted provider without a key must fail early: %v", err)
	}
	// ...but a local server on a loopback address does not.
	if code, _, _ := invoke(t, "setup", "--reviewer", "ollama", "--model", "qwen"); code != 0 {
		t.Fatal("setup --reviewer ollama failed")
	}
	if client, _, err := backend.Open(""); err != nil || client.Profile().Endpoint != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Fatalf("ollama: %+v %v", client, err)
	}
	if code, _, _ := invoke(t, "init", "--kind", "anthropic", "--name", "nomodel"); code != 2 {
		t.Fatalf("a hosted profile without a model must be rejected, got %d", code)
	}
}

func TestDoctorChecksProfilesWithoutCallingAModel(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	if code, _, _ := invoke(t, "doctor"); code != 2 {
		t.Fatalf("no profile: exit %d, want 2", code)
	}
	invoke(t, "init", "--kind", "anthropic", "--model", "m")
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "FAIL api key  ANTHROPIC_API_KEY is not set") || !strings.Contains(out, "ok profile") {
		t.Fatalf("missing key: %d %s", code, out)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	code, out, _ = invoke(t, "doctor", "--format", "json")
	var report struct {
		OK     bool                    `json:"ok"`
		Checks []struct{ Name string } `json:"checks"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || !report.OK || len(report.Checks) != 3 || strings.Contains(out, "sk-test") {
		t.Fatalf("with key: %d %s", code, out)
	}
	invoke(t, "init", "--kind", "command", "--name", "agent", "--command", `["sh","-c","true"]`, "--sandbox", "none")
	if code, out, _ = invoke(t, "doctor", "agent"); code != 0 || !strings.Contains(out, "ok start") {
		t.Fatalf("command profile: %d %s", code, out)
	}
}

func TestDryRunShowsWhatWouldBeSentWithoutAProfileOrAnyCall(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	if code, out, diagnostic := invoke(t, "review", "--dry-run", "--working", "--base", "HEAD"); code != 0 || !strings.Contains(out, "Would review 1 changed file(s)") || !strings.Contains(out, "code.go") || !strings.Contains(out, "no profile configured") {
		t.Fatalf("text dry run: %d %s %s", code, out, diagnostic)
	}
	var calls atomic.Int32
	server := provider(t, &calls)
	invoke(t, "init", "--endpoint", server.URL+"/v1/chat/completions", "--model", "fake")
	code, out, _ := invoke(t, "review", "--dry-run", "--working", "--base", "HEAD", "--format", "json")
	var shown struct {
		Destination string             `json:"destination"`
		Request     core.ReviewRequest `json:"request"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &shown) != nil || !strings.Contains(shown.Destination, "model fake") || len(shown.Request.Lines) != 1 || shown.Request.Lines[0].Text != "after" || calls.Load() != 0 {
		t.Fatalf("json dry run: %d %s calls %d", code, out, calls.Load())
	}
	if code, _, _ := invoke(t, "review", "--dry-run", "--base", "diffuse-missing-base"); code != 3 {
		t.Fatalf("an unusable base must fail preparation (3), got %d", code)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("DIFFUSE_HOME"), "reviews")); err == nil {
		t.Fatal("a dry run must not write history")
	}
}
