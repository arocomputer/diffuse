package harness

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness/tools"
)

// Agent reviews through the operator's own claude program and its sign-in.
const Agent = "claude"

const agentTools = "mcp__diffuse__"

// ErrSignedOut means claude has no usable sign-in. SignInAgent can start one.
var ErrSignedOut = errors.New("Claude Code is not signed in. Run 'claude auth login'")

// agentMinimum is the oldest Claude Code release whose isolation was tested.
var agentMinimum = []int{2, 1, 300}

// agentSettings denies file reads even if an @path in a diff is expanded.
const agentSettings = `{"disableAllHooks":true,"permissions":{"deny":["Read"]}}`

// agentEnvironment turns off everything that would add to the review, read
// files or keep a copy. Without the first entry, an @path in a reviewed diff
// attaches that file from the operator's disk.
var agentEnvironment = []string{
	"CLAUDE_CODE_DISABLE_ATTACHMENTS=1",
	"CLAUDE_CODE_DISABLE_CLAUDE_MDS=1",
	"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
	"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	"CLAUDE_CODE_DISABLE_NONSTREAMING_FALLBACK=1",
	"CLAUDE_CODE_DISABLE_REFUSAL_FALLBACK=1",
	"DISABLE_AUTOUPDATER=1",
	"DISABLE_AUTO_COMPACT=1",
	"ENABLE_TOOL_SEARCH=false",
	"MCP_TOOL_TIMEOUT=3600000",
}

// agent is a dialogue with a claude process that can use only Diffuse's tools.
// Claude Code keeps the transcript and retries requests itself. It calls the
// tools over loopback HTTP and waits there until the review loop has run them.
type agent struct {
	prompt      string
	definitions []tools.Definition
	preview     bool
	version     string
	dir         string
	token       string
	server      *http.Server
	command     *exec.Cmd
	stdin       io.WriteCloser
	events      *bufio.Scanner
	stop        context.CancelFunc
	mu          sync.Mutex
	answers     map[string]chan string
}

// newAgent checks the installed program before any source is sent to it.
func (c *Client) newAgent(ctx context.Context, system, user string, diff tools.Result, definitions []tools.Definition) (dialogue, error) {
	program, version, err := findAgent(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "diffuse-claude-")
	if err != nil {
		return nil, errors.New("cannot create a private directory for Claude Code")
	}
	a := &agent{
		prompt: newHistory(user, diff).messages[0].Text, definitions: definitions, preview: c.show != nil,
		version: version, dir: dir, token: rand.Text(), answers: map[string]chan string{},
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		a.close()
		return nil, errors.New("cannot serve the review tools to Claude Code")
	}
	a.server = &http.Server{Handler: a, ReadHeaderTimeout: 10 * time.Second}
	go a.server.Serve(listener)
	// Arguments are visible to other local users, so the token goes in a file.
	servers, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"diffuse": map[string]any{
		"type": "http", "url": "http://" + listener.Addr().String(), "headers": map[string]string{"Authorization": "Bearer " + a.token},
	}}})
	for name, data := range map[string][]byte{"tools.json": servers, "system.md": []byte(system)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			a.close()
			return nil, errors.New("cannot write the review setup for Claude Code")
		}
	}
	args := []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--no-session-persistence", "--disable-slash-commands", "--setting-sources=", "--settings", agentSettings,
		"--tools", "", "--strict-mcp-config", "--mcp-config", filepath.Join(dir, "tools.json"),
		"--permission-mode", "dontAsk", "--allowedTools", agentTools + "*",
		"--system-prompt-file", filepath.Join(dir, "system.md"),
		"--model=" + c.config.Model, "--effort=" + c.profile.ReasoningEffort,
	}
	runCtx, stop := context.WithCancel(ctx)
	a.stop = stop
	a.command = agentCommand(runCtx, program, dir, args...)
	a.command.Env = append(a.command.Env, "CLAUDE_CODE_MAX_OUTPUT_TOKENS="+strconv.Itoa(c.config.MaxCompletionTokens))
	if a.stdin, err = a.command.StdinPipe(); err == nil {
		var stdout io.Reader
		if stdout, err = a.command.StdoutPipe(); err == nil {
			a.events = bufio.NewScanner(stdout)
			a.events.Buffer(nil, maxReceivedBytes)
			err = a.command.Start()
		}
	}
	if err != nil {
		a.command = nil
		a.close()
		return nil, errors.New("cannot start Claude Code")
	}
	return a, nil
}

// close asks claude to exit, which lets it remove its own session record, and
// then stops anything left and deletes the review's files.
func (a *agent) close() {
	if a.stop != nil {
		a.stop()
	}
	if a.command != nil {
		a.command.Wait()
		syscall.Kill(-a.command.Process.Pid, syscall.SIGKILL)
	}
	if a.server != nil {
		a.server.Close()
	}
	os.RemoveAll(a.dir)
}

// next answers the waiting tool calls, or sends a message when there are none,
// and reads Claude's next complete reply. Its errors never quote Claude Code.
func (a *agent) next(ctx context.Context, pending update, stats *engine.Stats) (turn, error) {
	stats.Requests++
	stats.ClaudeCode = a.version
	last := len(pending.results) - 1
	for i, result := range pending.results {
		if i == last && pending.reminder != "" {
			result.Output += "\n\n" + pending.reminder
		}
		select {
		case a.answer(result.ID) <- result.Output:
		default:
		}
	}
	if last < 0 {
		text := strings.TrimSpace(a.prompt + "\n\n" + pending.reminder)
		a.prompt = ""
		message := map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": text}}
		// A failed write means the process has ended, which read reports.
		json.NewEncoder(a.stdin).Encode(message)
	}
	reply, err := a.read(stats)
	stats.ReceivedBytes += reply.Received
	switch {
	case ctx.Err() != nil:
		return reply, errors.New("Review stopped")
	case reply.Received > maxResponseBytes || stats.ReceivedBytes > maxReceivedBytes:
		return reply, errors.New("Provider response exceeds byte budget")
	}
	return reply, err
}

type agentUsage struct {
	Input   int64 `json:"input_tokens"`
	Read    int64 `json:"cache_read_input_tokens"`
	Written int64 `json:"cache_creation_input_tokens"`
	Output  int64 `json:"output_tokens"`
}

func (a *agent) read(stats *engine.Stats) (turn, error) {
	var reply turn
	var text strings.Builder
	var failure, stop string
	for a.events.Scan() {
		var e struct {
			Type    string
			Subtype string
			Parent  string `json:"parent_tool_use_id"`
			IsError bool   `json:"is_error"`
			Error   any
			Message json.RawMessage
			Event   struct {
				Type    string
				Delta   json.RawMessage
				Usage   agentUsage
				Message struct {
					Model string
					Usage agentUsage
				}
			}
		}
		if json.Unmarshal(a.events.Bytes(), &e) != nil || e.Parent != "" {
			continue
		}
		switch e.Type {
		case "system":
			if e.Subtype == "api_retry" {
				stats.Requests++
				stats.Retries++
			}
		case "stream_event":
			reply.Received += len(e.Event.Delta)
			switch e.Event.Type {
			case "message_start":
				// A retried request starts its message again.
				u := e.Event.Message.Usage
				reply.Calls, reply.Model = nil, e.Event.Message.Model
				reply.Usage = engine.TokenUsage{PromptTokens: u.Input + u.Read + u.Written, CachedInputTokens: u.Read, CacheWriteTokens: u.Written}
				text.Reset()
			case "message_delta":
				var delta struct {
					Reason string `json:"stop_reason"`
				}
				json.Unmarshal(e.Event.Delta, &delta)
				stop = delta.Reason
				reply.Usage.CompletionTokens, reply.Usage.UsageKnown = e.Event.Usage.Output, true
			case "message_stop":
				switch stop {
				case "max_tokens":
					return reply, errors.New("Provider reached the completion token limit")
				case "refusal":
					return reply, errors.New("Provider declined the review")
				}
				if len(reply.Calls) > 0 {
					return a.finish(reply, text.String()), nil
				}
			}
		case "assistant":
			if code, _ := e.Error.(string); code != "" {
				failure = code
				continue
			}
			var message struct {
				Content []struct {
					Type, ID, Name, Text string
					Input                json.RawMessage
				}
			}
			if json.Unmarshal(e.Message, &message) != nil {
				return reply, errors.New("Provider returned an unreadable reply")
			}
			for _, block := range message.Content {
				switch block.Type {
				case "text":
					text.WriteString(block.Text)
				case "tool_use":
					reply.Calls = append(reply.Calls, call{block.ID, strings.TrimPrefix(block.Name, agentTools), string(block.Input)})
				}
			}
		case "result":
			if failure != "" || e.IsError || e.Subtype != "success" {
				return reply, explainAgent(failure)
			}
			return a.finish(reply, text.String()), nil
		}
	}
	if failure != "" {
		return reply, explainAgent(failure)
	}
	return reply, errors.New("Claude Code stopped before finishing its reply")
}

func (a *agent) finish(reply turn, text string) turn {
	if a.preview {
		reply.Message = publicUpdate(text, "")
	}
	return reply
}

// explainAgent turns Claude Code's error category into advice.
func explainAgent(code string) error {
	switch code {
	case "authentication_failed", "oauth_org_not_allowed":
		return ErrSignedOut
	case "rate_limit":
		return errors.New("Claude usage limit reached")
	case "billing_error", "account_on_hold":
		return errors.New("Claude account needs attention. Open 'claude' to see why")
	case "model_not_found":
		return errors.New("Claude account cannot use this model")
	case "max_output_tokens":
		return errors.New("Provider reached the completion token limit")
	case "overloaded", "server_error":
		return errors.New("Anthropic is temporarily unavailable")
	}
	return errors.New("Claude Code could not finish its reply")
}

func (a *agent) answer(id string) chan string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.answers[id] == nil {
		a.answers[id] = make(chan string, 1)
	}
	return a.answers[id]
}

// ServeHTTP offers the review tools over MCP. It never runs one: a call waits
// for the answer that the review loop gives to the same tool call ID.
func (a *agent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.token)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		ID     json.RawMessage
		Method string
		Params struct {
			Version string `json:"protocolVersion"`
			Meta    struct {
				Call string `json:"claudecode/toolUseId"`
			} `json:"_meta"`
		}
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxResponseBytes)).Decode(&request) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if request.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": request.ID}
	switch request.Method {
	case "initialize":
		reply["result"] = map[string]any{
			"protocolVersion": request.Params.Version, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]string{"name": "diffuse", "version": "1"},
		}
	case "tools/list":
		list := []map[string]any{}
		for _, d := range a.definitions {
			list = append(list, map[string]any{"name": d.Name, "description": d.Description, "inputSchema": d.Schema,
				// Larger results would be saved to disk instead of sent.
				"_meta": map[string]any{"anthropic/alwaysLoad": true, "anthropic/maxResultSizeChars": 500_000}})
		}
		reply["result"] = map[string]any{"tools": list}
	case "tools/call":
		select {
		case text := <-a.answer(request.Params.Meta.Call):
			reply["result"] = map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}
		case <-r.Context().Done():
			return
		}
	default:
		reply["error"] = map[string]any{"code": -32601, "message": "method not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(reply)
}

// agentCommand runs claude outside the checkout. It passes the variables
// claude needs to find its own sign-in, but no API key, alternative endpoint,
// proxy or other credential.
func agentCommand(ctx context.Context, program, dir string, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, program, args...)
	command.Dir = dir
	for _, name := range []string{"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "CLAUDE_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS"} {
		if value, ok := os.LookupEnv(name); ok {
			command.Env = append(command.Env, name+"="+value)
		}
	}
	command.Env = append(command.Env, agentEnvironment...)
	// Its logs and scratch files go where close removes them.
	command.Env = append(command.Env, "TMPDIR="+dir, "XDG_CACHE_HOME="+dir)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGTERM) }
	command.WaitDelay = 2 * time.Second
	return command
}

func agentOutput(ctx context.Context, program string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "diffuse-claude-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	// The status command reports being signed out through its exit code too.
	output, _ := agentCommand(ctx, program, dir, args...).Output()
	return output
}

// findAgent returns the installed program and its version.
func findAgent(ctx context.Context) (program, version string, err error) {
	program, err = exec.LookPath("claude")
	if err != nil {
		return "", "", errors.New("Claude Code is not installed. Install it from https://code.claude.com, then run 'claude auth login'")
	}
	version, _, _ = strings.Cut(strings.TrimSpace(string(agentOutput(ctx, program, "--version"))), " ")
	var numbers []int
	for _, part := range strings.Split(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return "", "", errors.New("Claude Code did not report its version. Run 'claude update'")
		}
		numbers = append(numbers, n)
	}
	if slices.Compare(numbers, agentMinimum) < 0 {
		return "", "", fmt.Errorf("Claude Code %s is too old for Diffuse. Run 'claude update'", version)
	}
	return program, version, nil
}

// CheckAgent describes the operator's Claude Code installation, or explains
// what to fix. It makes no model request and never reads the sign-in itself.
func CheckAgent(ctx context.Context) (string, error) {
	program, version, err := findAgent(ctx)
	if err != nil {
		return "", err
	}
	var status struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if json.Unmarshal(agentOutput(ctx, program, "auth", "status"), &status) != nil || !status.LoggedIn {
		return "", ErrSignedOut
	}
	return "Claude Code " + version + " · signed in", nil
}

// SignInAgent runs Claude Code's own sign-in on the operator's terminal. It
// keeps their environment, so a browser can open, but starts in an empty
// directory because a checkout's Claude settings are untrusted.
func SignInAgent(ctx context.Context, in io.Reader, out io.Writer) error {
	program, _, err := findAgent(ctx)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "diffuse-claude-")
	if err != nil {
		return errors.New("cannot create a private directory for Claude Code")
	}
	defer os.RemoveAll(dir)
	command := exec.CommandContext(ctx, program, "auth", "login")
	command.Dir, command.Stdin, command.Stdout, command.Stderr = dir, in, out, out
	// An interrupt lets claude restore the terminal before it exits.
	command.Cancel = func() error { return command.Process.Signal(os.Interrupt) }
	command.WaitDelay = 2 * time.Second
	if command.Run() != nil {
		return errors.New("Claude Code sign-in did not finish")
	}
	return nil
}
