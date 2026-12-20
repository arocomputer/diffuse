package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// fakeTurn is one scripted reply. Error ends the run the way Claude Code
// reports a failed request, and Hang never finishes the reply.
type fakeTurn struct {
	Text  string
	Calls []call
	Stop  string
	Error string
	Hang  bool
}

// The test binary stands in for claude when fakeAgent's script starts it.
func init() {
	if dir := os.Getenv("DIFFUSE_FAKE_CLAUDE"); dir != "" {
		fakeClaude(dir, os.Args[1:])
		os.Exit(0)
	}
}

// fakeAgent puts a scripted claude on PATH and returns the directory where it
// records what it was given.
func fakeAgent(t *testing.T, version string, turns ...fakeTurn) string {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script, _ := json.Marshal(turns)
	for name, data := range map[string]string{
		"claude":  "#!/bin/sh\nGORACE=atexit_sleep_ms=0 DIFFUSE_FAKE_CLAUDE='" + dir + "' exec '" + self + "' \"$@\"\n",
		"version": version, "turns": string(script),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", t.TempDir())
	return dir
}

func fakeClaude(dir string, args []string) {
	record := func(name, text string) {
		f, _ := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		f.WriteString(text + "\n")
		f.Close()
	}
	if args[0] == "--version" {
		version, _ := os.ReadFile(filepath.Join(dir, "version"))
		os.Stdout.WriteString(string(version) + " (Claude Code)\n")
		return
	}
	record("pid", strconv.Itoa(os.Getpid()))
	record("args", strings.Join(args, "\n"))
	record("env", strings.Join(os.Environ(), "\n"))
	var setup struct {
		Servers map[string]struct {
			URL     string
			Headers map[string]string
		} `json:"mcpServers"`
	}
	data, _ := os.ReadFile(args[slices.Index(args, "--mcp-config")+1])
	json.Unmarshal(data, &setup)
	ask := func(method string, params any) string {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		r, _ := http.NewRequest("POST", setup.Servers["diffuse"].URL, bytes.NewReader(body))
		for name, value := range setup.Servers["diffuse"].Headers {
			r.Header.Set(name, value)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			return err.Error()
		}
		defer res.Body.Close()
		var reply struct {
			Result struct {
				Tools   []struct{ Name string }
				Content []struct{ Text string }
			}
		}
		json.NewDecoder(res.Body).Decode(&reply)
		var text []string
		for _, tool := range reply.Result.Tools {
			text = append(text, tool.Name)
		}
		for _, part := range reply.Result.Content {
			text = append(text, part.Text)
		}
		return strings.Join(text, " ")
	}
	emit := json.NewEncoder(os.Stdout).Encode
	stream := func(event map[string]any) { emit(map[string]any{"type": "stream_event", "event": event}) }
	record("tools", ask("tools/list", nil))
	var turns []fakeTurn
	data, _ = os.ReadFile(filepath.Join(dir, "turns"))
	json.Unmarshal(data, &turns)
	input := bufio.NewScanner(os.Stdin)
	input.Buffer(nil, 4<<20)
	for waiting := true; ; {
		if waiting {
			if !input.Scan() {
				return
			}
			record("seen", input.Text())
		}
		if len(turns) == 0 {
			select {}
		}
		reply := turns[0]
		turns = turns[1:]
		if reply.Error != "" {
			emit(map[string]any{"type": "assistant", "error": reply.Error, "message": map[string]any{"content": []any{map[string]string{"type": "text", "text": "PRIVATE DETAIL"}}}})
			emit(map[string]any{"type": "result", "subtype": "success", "is_error": true, "result": "PRIVATE DETAIL"})
			return
		}
		stream(map[string]any{"type": "message_start", "message": map[string]any{"model": "reported-model", "usage": map[string]int{"input_tokens": 10, "cache_read_input_tokens": 5, "cache_creation_input_tokens": 2, "output_tokens": 1}}})
		if reply.Hang {
			record("hanging", "")
			select {}
		}
		content := []any{map[string]string{"type": "text", "text": reply.Text}}
		for _, c := range reply.Calls {
			content = append(content, map[string]any{"type": "tool_use", "id": c.ID, "name": "mcp__diffuse__" + c.Name, "input": json.RawMessage(c.Arguments)})
		}
		for _, block := range content {
			emit(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{block}}})
		}
		stream(map[string]any{"type": "message_delta", "delta": map[string]string{"stop_reason": reply.Stop}, "usage": map[string]int{"output_tokens": 7}})
		stream(map[string]any{"type": "message_stop"})
		for _, c := range reply.Calls {
			record("seen", ask("tools/call", map[string]any{"name": c.Name, "_meta": map[string]string{"claudecode/toolUseId": c.ID}}))
		}
		if waiting = len(reply.Calls) == 0; waiting {
			emit(map[string]any{"type": "result", "subtype": "success"})
		}
	}
}

func runAgent(t *testing.T, ctx context.Context, show func(Activity)) engine.Result {
	t.Helper()
	c, err := New(Config{Protocol: Agent, Endpoint: "https://api.anthropic.com/v1/messages", Model: "claude-test"})
	if err != nil {
		t.Fatal(err)
	}
	if show != nil {
		c = c.WithActivity(show)
	}
	request, source := reviewInput()
	result := c.Run(ctx, request, source)
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Errorf("left %v behind", left)
	}
	return result
}

func recorded(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestClaudeReviewsWithDiffuseTools(t *testing.T) {
	dir := fakeAgent(t, "9.0.0",
		fakeTurn{Text: "Checking the new value.", Calls: []call{{"1", "read", readHead}, {"2", "search", searchHead}}},
		fakeTurn{Calls: []call{{"3", "report", reportArgs("after")}}},
		fakeTurn{Calls: []call{{"4", "finish", finishOne}}})
	var shown []Activity
	r := runAgent(t, t.Context(), func(a Activity) { shown = append(shown, a) })
	if !r.Concluded || r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 {
		t.Fatalf("%+v", r.Report)
	}
	want := engine.TokenUsage{PromptTokens: 51, CompletionTokens: 21, CachedInputTokens: 15, CacheWriteTokens: 6, UsageKnown: true}
	if r.Stats.Requests != 3 || r.Stats.ToolCalls != 4 || r.Stats.TokenUsage != want || r.Stats.ReportedModel != "reported-model" || r.Stats.ClaudeCode != "9.0.0" {
		t.Fatalf("%+v", r.Stats)
	}
	var tools []string
	for _, a := range shown {
		tools = append(tools, a.Tool+a.Message)
	}
	if got := strings.Join(tools, ","); got != "diff,Checking the new value.,read,search" {
		t.Fatalf("showed %s", got)
	}
	if seen := recorded(t, dir, "seen"); !strings.Contains(seen, "Initial diff (untrusted source)") || !strings.Contains(seen, "1\tafter") || !strings.Contains(seen, "recorded finding 1") {
		t.Fatalf("claude saw %s", seen)
	}
	if tools := recorded(t, dir, "tools"); tools != "read search diff report finish\n" {
		t.Fatalf("offered %s", tools)
	}
}

func TestClaudeGetsNoFilesToolsOrCredentials(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "GITHUB_TOKEN", "HTTPS_PROXY"} {
		t.Setenv(name, "leaked")
	}
	dir := fakeAgent(t, "9.0.0", fakeTurn{Calls: []call{{"1", "finish", finishDone}}})
	if r := runAgent(t, t.Context(), nil); !r.Concluded {
		t.Fatalf("%+v", r.Report)
	}
	env, args := recorded(t, dir, "env"), recorded(t, dir, "args")
	if strings.Contains(env, "leaked") || !strings.Contains(env, "CLAUDE_CODE_DISABLE_ATTACHMENTS=1\n") {
		t.Fatalf("environment %s", env)
	}
	for _, want := range []string{"--tools\n\n", `"deny":["Read"]`, "--setting-sources=\n", "--strict-mcp-config\n", "--no-session-persistence\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %s", want, args)
		}
	}
	if strings.Contains(args, "Bearer") || strings.Contains(args, "after") {
		t.Fatalf("private input in arguments: %s", args)
	}
}

func TestClaudeProseGetsOneReminder(t *testing.T) {
	dir := fakeAgent(t, "9.0.0", fakeTurn{Text: "Looks fine."}, fakeTurn{Calls: []call{{"1", "finish", finishDone}}})
	if r := runAgent(t, t.Context(), nil); !r.Concluded || r.Stats.Requests != 2 || !strings.Contains(recorded(t, dir, "seen"), "Prose cannot record a result") {
		t.Fatalf("%+v", r)
	}
}

func TestClaudeFailuresGiveAdviceWithoutItsText(t *testing.T) {
	for want, reply := range map[string]fakeTurn{
		"Claude Code is not signed in. Run 'claude auth login'": {Error: "authentication_failed"},
		"Claude usage limit reached":                            {Error: "rate_limit"},
		"Claude Code could not finish its reply":                {Error: "something_new"},
		"Provider reached the completion token limit":           {Stop: "max_tokens", Calls: []call{{"1", "finish", finishDone}}},
		"Provider declined the review":                          {Stop: "refusal"},
	} {
		fakeAgent(t, "9.0.0", reply)
		if r := runAgent(t, t.Context(), nil); r.Concluded || r.Report.Reason != want {
			t.Errorf("got %q, want %q", r.Report.Reason, want)
		}
	}
}

func TestUntestedClaudeCodeNeverReceivesSource(t *testing.T) {
	for _, version := range []string{"2.1.299", "unknown"} {
		dir := fakeAgent(t, version, fakeTurn{Calls: []call{{"1", "finish", finishDone}}})
		r := runAgent(t, t.Context(), nil)
		if _, err := os.Stat(filepath.Join(dir, "args")); err == nil || !strings.Contains(r.Report.Reason, "claude update") {
			t.Errorf("%s: %q, started %v", version, r.Report.Reason, err == nil)
		}
	}
}

func TestCancelledReviewStopsClaude(t *testing.T) {
	dir := fakeAgent(t, "9.0.0", fakeTurn{Hang: true})
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(dir, "hanging")); err == nil {
				cancel()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	r := runAgent(t, ctx, nil)
	pid, _ := strconv.Atoi(strings.TrimSpace(recorded(t, dir, "pid")))
	if r.Report.Outcome != report.Cancelled || syscall.Kill(pid, 0) != syscall.ESRCH {
		t.Fatalf("%s, process %d", r.Report.Outcome, pid)
	}
}

func TestReviewToolsRefuseOtherLocalPrograms(t *testing.T) {
	a := &agent{token: "right"}
	for token, want := range map[string]int{"": 401, "Bearer wrong": 401, "Bearer right": 200} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"id":1,"method":"tools/list"}`))
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		if a.ServeHTTP(w, r); w.Code != want {
			t.Errorf("%q: %d", token, w.Code)
		}
	}
}
