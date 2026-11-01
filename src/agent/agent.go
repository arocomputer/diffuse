// Package agent runs an external coding agent (Claude Code or Codex)
// as a bounded reviewer of a read-only copy of the captured change.
//
// Diffuse owns the boundary, not the vendor: the agent sees only a temporary
// directory holding admitted base and head files, runs with a scrubbed
// environment and its own login directory, and its answer is accepted only after
// the shared report validator checks it against the pinned input. Where the host
// allows it, the process also runs inside a bubblewrap sandbox that hides the
// user's home directory.
package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/arocomputer/diffuse/src/engine"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

const (
	// Kinds an agent profile can name.
	Claude = "claude"
	Codex  = "codex"

	maxOutputBytes = 2 << 20
	defaultTimeout = 10 * time.Minute
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Config is operator-owned execution configuration, never repository-discovered.
type Config struct {
	Kind string
	// Executable is the agent binary; Diffuse points it at its own managed copy.
	Executable string
	Model      string
	// Home is the agent's private state directory holding its login. It is the
	// agent's HOME, so the user's real home is never exposed to it.
	Home string
	// PassEnv names extra environment variables to forward, such as an API key.
	PassEnv []string
	// Sandbox is "bwrap", "none", or empty to use bwrap when installed and fail
	// otherwise, so running without isolation is always an explicit choice.
	Sandbox string
	Timeout time.Duration
}

// Client runs one configured agent. Safe for sequential use.
type Client struct {
	config  Config
	exe     string
	sandbox string
	profile engine.Profile
}

// New validates configuration and locates the executable before any source is
// captured or disclosed.
func New(config Config) (*Client, error) {
	c := &Client{config: config}
	switch config.Kind {
	case Claude, Codex:
		name := config.Executable
		if name == "" {
			name = config.Kind
		}
		path, err := exec.LookPath(name)
		if err != nil {
			return nil, fmt.Errorf("%s executable %q not found in PATH", config.Kind, name)
		}
		c.exe = path
	default:
		return nil, fmt.Errorf("unsupported agent kind %q", config.Kind)
	}
	if !filepath.IsAbs(config.Home) {
		return nil, errors.New("agent home must be an absolute path")
	}
	if config.Model != "" && (len(config.Model) > 200 || strings.ContainsAny(config.Model, " \t\r\n\x00")) {
		return nil, errors.New("invalid model identifier")
	}
	for _, name := range config.PassEnv {
		if !envName.MatchString(name) {
			return nil, fmt.Errorf("invalid environment variable name %q", name)
		}
	}
	switch config.Sandbox {
	case "none":
		c.sandbox = "none"
	case "", "bwrap":
		if _, err := exec.LookPath("bwrap"); err != nil {
			return nil, errors.New("no sandbox available: install bubblewrap, or set sandbox = \"none\" in the profile to run the agent without isolation (it can then read any file your user can)")
		}
		c.sandbox = "bwrap"
	default:
		return nil, fmt.Errorf("unsupported sandbox %q", config.Sandbox)
	}
	if config.Timeout == 0 {
		c.config.Timeout = defaultTimeout
	}
	if c.config.Timeout < time.Second || c.config.Timeout > time.Hour || c.config.Timeout%time.Second != 0 {
		return nil, errors.New("timeout must be whole seconds between 1s and 1h")
	}
	// Codex refuses to start when CODEX_HOME does not exist, so create the vendor
	// state directory along with the agent home.
	for _, dir := range []string{config.Home, filepath.Join(config.Home, ".claude"), filepath.Join(config.Home, ".codex")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	c.profile = engine.Profile{Adapter: config.Kind + "-agent-v1", Model: config.Model, TimeoutSeconds: int(c.config.Timeout / time.Second)}
	data, _ := json.Marshal(struct {
		Profile engine.Profile
		Prompt  string
		Argv    []string
		Sandbox string
	}{c.profile, prompt, c.arguments("WORKSPACE", "OUTPUT"), c.sandbox})
	sum := sha256.Sum256(data)
	c.profile.Digest = hex.EncodeToString(sum[:])
	return c, nil
}

// Profile identifies the adapter and effective limits, excluding paths and secrets.
func (c *Client) Profile() engine.Profile { return c.profile }

// Close releases nothing; each run cleans up its own temporary directory.
func (c *Client) Close() {}

// arguments returns the agent argv after the executable. The prompt is always stdin.
func (c *Client) arguments(workspaceDir, outputFile string) []string {
	var args []string
	switch c.config.Kind {
	case Claude:
		args = []string{"-p", "--tools", "Read,Grep,Glob", "--permission-mode", "dontAsk", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands"}
		if c.config.Model != "" {
			args = append(args, "--model", c.config.Model)
		}
	case Codex:
		args = []string{"exec", "--sandbox", "read-only", "--ephemeral", "--skip-git-repo-check", "--color", "never", "-C", workspaceDir, "-o", outputFile}
		if c.config.Model != "" {
			args = append(args, "-m", c.config.Model)
		}
		args = append(args, "-")
	}
	return args
}

// output is the report an agent returns. Identity is deliberately absent: Diffuse
// attaches the pinned identity itself so an agent cannot forge or omit it.
type output struct {
	Outcome       core.Outcome   `json:"outcome"`
	ReviewedFiles []string       `json:"reviewed_files"`
	Reason        string         `json:"reason"`
	Findings      []core.Finding `json:"findings"`
}

// Run materializes the admitted source, runs the agent once and returns its
// validated-shape report. Failures are terminal reports, never panics or errors.
func (c *Client) Run(parent context.Context, request core.ReviewRequest, source *workspace.Source, exclusions []workspace.Exclusion) engine.Result {
	started := time.Now()
	result := engine.Result{Profile: c.profile}
	finish := func(outcome core.Outcome, reason string, findings []core.Finding, reviewed []string) engine.Result {
		result.Report = core.ReviewReport{Identity: request.Identity, Outcome: outcome, Reason: reason, Findings: findings, ReviewedFiles: reviewed}
		if result.Report.Findings == nil {
			result.Report.Findings = []core.Finding{}
		}
		if result.Report.ReviewedFiles == nil {
			result.Report.ReviewedFiles = []string{}
		}
		result.Stats.ElapsedMillis = time.Since(started).Milliseconds()
		return result
	}
	work, err := os.MkdirTemp("", "diffuse-agent-")
	if err != nil {
		return finish(core.Failed, "Could not create the agent workspace", nil, nil)
	}
	defer os.RemoveAll(work)
	workspaceDir := filepath.Join(work, "ws")
	outDir := filepath.Join(work, "out")
	tempDir := filepath.Join(work, "tmp")
	for _, dir := range []string{workspaceDir, outDir, tempDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return finish(core.Failed, "Could not create the agent workspace", nil, nil)
		}
	}
	if err := source.Materialize(workspaceDir); err != nil {
		return finish(core.Failed, "Could not materialize the captured source", nil, nil)
	}
	change, _ := json.Marshal(struct {
		ChangedFiles  []string              `json:"changed_files"`
		Lines         []core.ChangedLine    `json:"lines"`
		ExcludedFiles []string              `json:"excluded_files"`
		Exclusions    []workspace.Exclusion `json:"exclusions"`
		Instructions  string                `json:"instructions,omitempty"`
	}{request.ChangedFiles, request.Lines, request.ExcludedFiles, exclusions, request.Instructions})
	if err := os.WriteFile(filepath.Join(workspaceDir, "change.json"), change, 0o400); err != nil {
		return finish(core.Failed, "Could not write the change description", nil, nil)
	}
	outputFile := filepath.Join(outDir, "last-message.txt")
	ctx, cancel := context.WithTimeout(parent, c.config.Timeout)
	defer cancel()
	argv := append([]string{c.exe}, c.arguments(workspaceDir, outputFile)...)
	if c.sandbox == "bwrap" {
		argv = append(c.bubblewrap(workspaceDir, outDir, tempDir), argv...)
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = workspaceDir
	cmd.Env = c.environment(tempDir)
	cmd.Stdin = strings.NewReader(prompt)
	stdout := &boundedBuffer{remaining: maxOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	if parent.Err() != nil {
		return finish(core.Cancelled, "Review cancelled", nil, nil)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return finish(core.Failed, "The agent exceeded its time budget", nil, nil)
	}
	if stdout.exceeded {
		return finish(core.Failed, "The agent produced more output than allowed", nil, nil)
	}
	if err != nil {
		return finish(core.Failed, "The agent exited with an error; check that it is signed in (diffuse login)", nil, nil)
	}
	text := stdout.buffer.Bytes()
	if c.config.Kind == Codex {
		if text, err = readBounded(outputFile); err != nil {
			return finish(core.Failed, "The agent returned no final message", nil, nil)
		}
	}
	report, err := parse(text)
	if err != nil {
		return finish(core.Failed, "The agent did not return a valid report", nil, nil)
	}
	return finish(report.Outcome, report.Reason, report.Findings, report.ReviewedFiles)
}

// parse extracts the single JSON object from an agent's final message, tolerating
// surrounding prose or a Markdown fence, and rejects unknown fields and bad outcomes.
func parse(text []byte) (output, error) {
	start, end := bytes.IndexByte(text, '{'), bytes.LastIndexByte(text, '}')
	if start < 0 || end < start {
		return output{}, errors.New("no JSON object")
	}
	var report output
	decoder := json.NewDecoder(bytes.NewReader(text[start : end+1]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		return output{}, err
	}
	if report.Outcome != core.Completed && report.Outcome != core.Partial {
		return output{}, errors.New("outcome must be completed or partial")
	}
	return report, nil
}

func readBounded(name string) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxOutputBytes))
}

// boundedBuffer fails writes past its limit so a runaway agent cannot exhaust memory.
type boundedBuffer struct {
	buffer    bytes.Buffer
	remaining int
	exceeded  bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.remaining {
		b.exceeded = true
		return 0, errors.New("agent output exceeds limit")
	}
	b.remaining -= len(p)
	return b.buffer.Write(p)
}
