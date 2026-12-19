package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func isolatedHome(t *testing.T) {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	previous := term.Interactive
	term.Interactive = func() bool { return false }
	t.Cleanup(func() { term.Interactive = previous })
	t.Setenv("DIFFUSE_API_KEY", "")
}

func TestReviewValidatesProfileBeforeCapturingSource(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{}, {"--format", "yaml"}, {"--unknown"}, {"--dry-run", "--publish"}} {
		var out, diagnostic bytes.Buffer
		if code := review(args, &out, &diagnostic); code != 2 || out.Len() != 0 || strings.Contains(diagnostic.String(), "preparation failed") {
			t.Fatalf("args %v: code %d, diagnostic %q", args, code, diagnostic.String())
		}
	}
	var out, diagnostic bytes.Buffer
	if review(nil, &out, &diagnostic); !strings.Contains(diagnostic.String(), "diffuse setup") {
		t.Fatalf("a missing profile should point at setup: %q", diagnostic.String())
	}
}

func TestReviewExitDistinguishesFindingsAndIncompleteExecution(t *testing.T) {
	for _, test := range []struct {
		outcome  report.Outcome
		findings int
		code     int
	}{{report.Completed, 0, 0}, {report.Completed, 1, 1}, {report.Partial, 0, 4}, {report.Partial, 1, 4}, {report.Failed, 0, 3}, {report.Cancelled, 0, 130}} {
		if code := reviewExit(report.Report{Outcome: test.outcome, Findings: make([]report.Finding, test.findings)}); code != test.code {
			t.Fatal("incorrect exit contract", test, code)
		}
	}
}

// fixtureGit runs against a disposable repository without operator configuration.
func fixtureGit(t *testing.T, directory string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Dir = directory
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + directory, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func fixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	fixtureGit(t, directory, "-c", "init.templateDir=", "init", "-q")
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, directory, "add", "code.go")
	fixtureGit(t, directory, "commit", "-qm", "fixture")
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return directory
}

func provider(t *testing.T, calls *atomic.Int32, findings ...report.Finding) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ready := readChanges(t, w, r); !ready {
			return
		}
		calls.Add(1)
		var names []string
		var args []map[string]any
		for _, f := range findings {
			names = append(names, "report")
			side := "head"
			if f.Removed {
				side = "base"
			}
			args = append(args, map[string]any{"side": side, "support": nil, "path": f.Path, "line": f.Line, "title": f.Title, "body": f.Body, "severity": "P1", "evidence": f.Evidence})
		}
		names = append(names, "finish")
		args = append(args, map[string]any{"new_findings": len(findings), "outcome": "completed", "reason": "", "title": "Update the example behavior", "summary": "The change edits code.go."})
		w.Write(toolTurn(names, args))
	}))
	t.Cleanup(server.Close)
	return server
}

func readChanges(t *testing.T, w http.ResponseWriter, r *http.Request) (report.Request, bool) {
	t.Helper()
	data, _ := io.ReadAll(r.Body)
	var payload struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	var input struct {
		Request report.Request `json:"request"`
	}
	if json.Unmarshal(data, &payload) != nil || len(payload.Messages) < 2 || json.NewDecoder(strings.NewReader(payload.Messages[1].Content)).Decode(&input) != nil {
		t.Error("unexpected provider payload")
		return report.Request{}, false
	}
	if len(payload.Messages) > 2 {
		return input.Request, true
	}
	var names []string
	var args []map[string]any
	for _, file := range input.Request.ChangedFiles {
		names = append(names, "diff")
		args = append(args, map[string]any{"path": file, "start": 1, "count": 200})
	}
	w.Write(toolTurn(names, args))
	return report.Request{}, false
}

func toolTurn(names []string, arguments []map[string]any) []byte {
	list := make([]map[string]any, len(names))
	for i, name := range names {
		args, _ := json.Marshal(arguments[i])
		list[i] = map[string]any{"id": fmt.Sprintf("call_%d", i), "type": "function", "function": map[string]string{"name": name, "arguments": string(args)}}
	}
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "tool_calls", "delta": map[string]any{"tool_calls": list}}}})
	return []byte("data: " + string(body) + "\n\ndata: [DONE]\n\n")
}

func invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := Run(args, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}

func useAPI(t *testing.T, serverURL string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	if code := manage.Run([]string{"setup", "--provider", "custom", "--endpoint", serverURL + "/v1/chat/completions", "--model", "fake"}, &out, &diagnostic); code != 0 {
		t.Fatalf("setup: %d %s", code, diagnostic.String())
	}
}

func TestReviewSavesAndReopensLocalHistory(t *testing.T) {
	isolatedHome(t)
	var calls atomic.Int32
	server := provider(t, &calls)
	t.Chdir(fixture(t))
	useAPI(t, server.URL)
	review := []string{"review", "--working", "--base", "HEAD", "--format", "json"}
	code, out, diagnostic := invoke(t, review...)
	var first struct {
		ReviewID string        `json:"review_id"`
		Report   report.Report `json:"report"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &first) != nil || first.ReviewID == "" || first.Report.Outcome != report.Completed || calls.Load() != 1 {
		t.Fatalf("first review: code %d, calls %d, %s %s", code, calls.Load(), out, diagnostic)
	}
	if code, _, _ = invoke(t, review...); code != 0 || calls.Load() != 2 {
		t.Fatalf("a second review must call the model again: code %d, calls %d", code, calls.Load())
	}
	if n := countRecords(t); n != 1 {
		t.Fatalf("one input and reviewer should keep one record, found %d", n)
	}
	if code, out, _ = invoke(t, "review", "show", "--format", "json"); code != 0 || !strings.Contains(out, `"outcome":"completed"`) {
		t.Fatalf("show latest for HEAD: %d %s", code, out)
	}
	if code, out, _ = invoke(t, "review", "show", "--format", "markdown"); code != 0 || calls.Load() != 2 || !strings.HasPrefix(out, "## "+first.Report.Title+"\n\n"+first.Report.Summary) || strings.Contains(out, "<!-- diffuse:") {
		t.Fatalf("saved Markdown: %d %s", code, out)
	}
	if code, out, _ = invoke(t, "review", "show", first.ReviewID[:6]); code != 0 || strings.Contains(out, first.ReviewID) || !strings.Contains(out, first.Report.Title) {
		t.Fatalf("show by ID prefix: %d %s", code, out)
	}
	if code, _, _ = invoke(t, "review", "show", "ffffffff"); code != 1 {
		t.Fatalf("an unknown review exits %d, want 1", code)
	}
}

func countRecords(t *testing.T) int {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.Getenv("DIFFUSE_HOME"), "sessions", "*", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return len(matches)
}

func TestInstructionsReachTheModel(t *testing.T) {
	isolatedHome(t)
	var calls atomic.Int32
	var seen atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, ready := readChanges(t, w, r)
		if !ready {
			return
		}
		calls.Add(1)
		seen.Store(request.Instructions)
		w.Write(toolTurn([]string{"finish"}, []map[string]any{{"new_findings": 0, "outcome": "completed", "reason": "", "title": "Update the example behavior", "summary": "The change edits code.go."}}))
	}))
	t.Cleanup(server.Close)
	t.Chdir(fixture(t))
	useAPI(t, server.URL)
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

func TestDryRunShowsWhatWouldBeSentWithoutAReviewerOrAnyCall(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	if code, out, diagnostic := invoke(t, "review", "--dry-run", "--working", "--base", "HEAD"); code != 0 || !strings.Contains(out, "Would review 1 changed file(s)") || !strings.Contains(out, "code.go") || !strings.Contains(out, "diffuse setup") {
		t.Fatalf("text dry run: %d %s %s", code, out, diagnostic)
	}
	var calls atomic.Int32
	server := provider(t, &calls)
	useAPI(t, server.URL)
	code, out, _ := invoke(t, "review", "--dry-run", "--working", "--base", "HEAD", "--format", "json")
	var shown struct {
		Destination string         `json:"destination"`
		Request     report.Request `json:"request"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &shown) != nil || shown.Destination != "diffuse · custom · "+server.URL+"/v1/chat/completions · model fake" || len(shown.Request.Lines) != 2 || !shown.Request.Lines[0].Removed || shown.Request.Lines[1].Text != "after" || calls.Load() != 0 {
		t.Fatalf("json dry run: %d %s calls %d", code, out, calls.Load())
	}
	if code, _, _ := invoke(t, "review", "--dry-run", "--base", "diffuse-missing-base"); code != 3 {
		t.Fatalf("an unusable base must fail preparation (3), got %d", code)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("DIFFUSE_HOME"), "sessions")); err == nil {
		t.Fatal("a dry run must not write history")
	}
}

func TestGuidanceFromTheBaseRevisionReachesTheModel(t *testing.T) {
	isolatedHome(t)
	var seen atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, ok := readChanges(t, w, r)
		if !ok {
			return
		}
		seen.Store(request.Instructions + "|" + request.Guidance)
		w.Write(toolTurn([]string{"finish"}, []map[string]any{{"new_findings": 0, "outcome": "partial", "reason": "stopping", "title": "Update the example behavior", "summary": "The change edits code.go."}}))
	}))
	t.Cleanup(server.Close)
	directory := fixture(t)
	t.Chdir(directory)
	useAPI(t, server.URL)
	if err := os.MkdirAll(filepath.Join(directory, ".diffuse"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, ".diffuse", "rules.md"), []byte("Committed guidance.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, directory, "add", ".diffuse/rules.md")
	fixtureGit(t, directory, "commit", "-qm", "guidance")
	if err := os.WriteFile(filepath.Join(directory, ".diffuse", "rules.md"), []byte("Edited guidance.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, diagnostic := invoke(t, "review", "--working", "--base", "HEAD", "--instructions", "focus")
	if code != 4 || seen.Load() != "focus|Committed guidance.\n" || !strings.Contains(diagnostic, "Guidance: .diffuse/rules.md\n") {
		t.Fatalf("code %d, model saw %v, %s", code, seen.Load(), diagnostic)
	}
	if code, out, _ := invoke(t, "review", "--dry-run", "--working", "--base", "HEAD"); code != 0 || !strings.Contains(out, "Guidance: .diffuse/rules.md (from the base revision)\n") {
		t.Fatalf("dry run: %d %s", code, out)
	}
	if err := os.WriteFile(filepath.Join(directory, ".diffuse", "rules.md"), []byte(strings.Repeat("x", 8<<10+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, directory, "add", ".diffuse/rules.md")
	fixtureGit(t, directory, "commit", "-qm", "oversized guidance")
	if code, _, diagnostic := invoke(t, "review", "--working", "--base", "HEAD"); code != 4 || seen.Load() != "|" || !strings.Contains(diagnostic, "Guidance ignored: .diffuse/rules.md in the base revision is not used because it is over 8 KiB\n") {
		t.Fatalf("oversized guidance: code %d, model saw %v, %s", code, seen.Load(), diagnostic)
	}
}

func TestReviewReopensCapturedDiffWithoutPublishingContext(t *testing.T) {
	isolatedHome(t)
	t.Chdir(fixture(t))
	var calls atomic.Int32
	useAPI(t, provider(t, &calls, report.Finding{Path: "code.go", Line: 1, Title: "Wrong result", Body: "Callers depend on the old result.", Evidence: "after"}).URL)
	code, out, diag := invoke(t, "review", "--working", "--format", "json")
	if code != 1 || strings.Contains(out, "before") || !json.Valid([]byte(out)) {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	if err := os.WriteFile("code.go", []byte("later\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag = invoke(t, "review", "show")
	if code != 0 || !strings.Contains(out, "- 1  before") || !strings.Contains(out, "+ 1  after") || strings.Contains(out, "later") || calls.Load() != 1 {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	for _, format := range []string{"json", "markdown"} {
		if code, out, _ := invoke(t, "review", "show", "--format", format); code != 0 || strings.Contains(out, "before") {
			t.Fatalf("context leaked into %s: %s", format, out)
		}
	}
}
