// Package share is what the external agents have in common: the sandboxed
// child-process Runner for an agent CLI described by a Spec (this file), its sign-in
// and doctor probes (login.go), the pinned download, verification and install of such
// an agent (install.go) and the embedded instructions every reviewer works under
// (instructions.go). It knows no agent by name: claude.Spec and codex.Spec configure it.
//
// The runner is an external coding agent (Claude Code or Codex) run as a bounded
// reviewer of a read-only copy of the captured change. Diffuse owns the boundary, not
// the vendor: the agent receives a temporary directory holding admitted base and head
// files and their diff, runs with a scrubbed environment and its own login directory,
// and its answer is accepted only after the shared report validator checks it against
// the pinned input. Where the host allows it, the process also runs inside the
// bubblewrap sandbox (package sandbox) exposing only allowlisted system paths, the
// agent's own directories and the run's directories.
package share

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/agents/share/sandbox"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

const (
	maxOutputBytes = 2 << 20
	defaultTimeout = 10 * time.Minute
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// forwarded are always passed through so the agent can reach its provider through
// a proxy and verify TLS, with locale preserved. Extra variables must be named in
// PassEnv; PATH is always constructed by Diffuse.
var forwarded = []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR", "LANG", "LC_ALL"}

// Spec describes one external agent to the shared code: the build Diffuse pins and
// installs, how it runs as a reviewer and how it signs in. claude.Spec and codex.Spec
// are the two; nothing else in this package tells the agents apart.
type Spec struct {
	// Kind is the reviewer's name in the config and its directory under
	// ~/.diffuse/agents, such as "claude"; Label is its display name, "Claude Code".
	Kind, Label string
	// Version is the pinned release, Binary the executable's file name and Artifacts
	// its downloads by GOOS/GOARCH. Helper, if set, is a second executable the agent
	// expects beside its own (Codex's code-mode host, without which it cannot read a
	// file); HelperArtifacts are its builds.
	Version         string
	Binary          string
	Artifacts       map[string]Artifact
	Helper          string
	HelperArtifacts map[string]Artifact
	// State is the agent's own directory inside its home, such as ".claude": the
	// sign-in and everything else it may write between runs. StateEnv is the variable
	// that points the agent at it.
	State, StateEnv string
	// Arguments is the argv after the executable for one review of the read-only copy
	// in workspaceDir; the prompt is always stdin. OutputFile reports that the final
	// message is read from outputFile, which Arguments named, instead of stdout.
	// confined reports that Diffuse's own sandbox surrounds the agent, so an agent
	// that starts a sandbox of its own (which cannot nest inside ours) may skip it.
	Arguments  func(model, workspaceDir, outputFile string, confined bool) []string
	OutputFile bool
	// Login and Status are the agent's own sign-in command and sign-in check.
	Login, Status []string
}

// Config is operator-owned execution configuration for one agent, never
// repository-discovered.
type Config struct {
	Spec Spec
	// Executable is the agent binary; Diffuse points it at its own managed copy.
	Executable string
	Model      string
	// Home is the agent's private directory and its HOME. The sandbox lets the agent
	// write only its own state directory in it (Spec.State), where the login lives;
	// other host directories require an explicit sandbox mount.
	Home string
	// PassEnv names extra variables to forward, such as an API key; PATH is fixed.
	PassEnv []string
	// Sandbox is "bwrap", "none", or empty to use bwrap when installed and fail
	// otherwise, so running without isolation is always an explicit choice.
	Sandbox string
	Timeout time.Duration
}

// CheckModel rejects a model identifier the agent cannot be given: longer than 200
// characters, or containing whitespace or NUL. Empty means the agent's own default and
// is accepted. setup calls it before installing anything, so a bad model is never saved.
func CheckModel(model string) error {
	if len(model) > 200 || strings.ContainsAny(model, " \t\r\n\x00") {
		return errors.New("invalid model identifier: at most 200 characters, with no whitespace or NUL")
	}
	return nil
}

// Runner runs one configured agent CLI as an engine.Investigator. Safe for sequential use.
type Runner struct {
	config  Config
	exe     string
	sandbox string
	profile engine.Profile
}

// NewRunner validates configuration and resolves the executable and the home before any
// source is captured or disclosed. Resolving symlinks lets the sandbox bind just the
// actual directories, without exposing launcher directories or intermediate symlink
// targets, and keeps the read-only executable directory from reappearing writable
// under an alias of the home.
func NewRunner(config Config) (*Runner, error) {
	c := &Runner{config: config}
	var err error
	if config.Spec.Kind == "" || config.Spec.Binary == "" || config.Spec.State == "" || config.Spec.Arguments == nil {
		return nil, errors.New("incomplete agent spec")
	}
	name := config.Executable
	if name == "" {
		name = config.Spec.Binary
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s executable %q not found in PATH", config.Spec.Kind, name)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	c.exe, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("resolve agent executable: %w", err)
	}
	if !filepath.IsAbs(config.Home) {
		return nil, errors.New("agent home must be an absolute path")
	}
	if err := CheckModel(config.Model); err != nil {
		return nil, err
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
			return nil, errors.New("no sandbox available: install bubblewrap, or set sandbox = \"none\" in the config to run the agent without isolation (it can then read any file your user can)")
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
	// Codex refuses to start when CODEX_HOME does not exist, so create the state
	// directory along with the agent home.
	for _, dir := range []string{config.Home, filepath.Join(config.Home, config.Spec.State)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	// The home is resolved like the executable: the sandbox binds real paths only, so a
	// symlinked ~/.diffuse cannot expose the read-only executable directory a second
	// time, writable, under its alias.
	if c.config.Home, err = filepath.EvalSymlinks(config.Home); err != nil {
		return nil, fmt.Errorf("resolve agent home: %w", err)
	}
	c.profile = engine.Profile{Adapter: config.Spec.Kind + "-agent-v1", Model: config.Model, TimeoutSeconds: int(c.config.Timeout / time.Second)}
	data, _ := json.Marshal(struct {
		Profile engine.Profile
		Prompt  string
		Argv    []string
		Sandbox string
	}{c.profile, Prompt, config.Spec.Arguments(config.Model, "WORKSPACE", "OUTPUT", c.sandbox == "bwrap"), c.sandbox})
	sum := sha256.Sum256(data)
	c.profile.Digest = hex.EncodeToString(sum[:])
	return c, nil
}

// Profile identifies the adapter and effective limits, excluding paths and secrets.
func (c *Runner) Profile() engine.Profile { return c.profile }

// Close releases nothing; each run cleans up its own temporary directory.
func (c *Runner) Close() {}

// environment builds the agent's complete environment. HOME is the agent's private
// directory and the agent's own config variable (Spec.StateEnv) points at its state
// directory in it.
// PATH contains only system tools and the resolved executable's directory, even if
// PassEnv names PATH.
func (c *Runner) environment(tempDir string) []string {
	env := []string{"HOME=" + c.config.Home, "TMPDIR=" + tempDir, "PATH=/usr/local/bin:/usr/bin:/bin:" + filepath.Dir(c.exe)}
	env = append(env, c.config.Spec.StateEnv+"="+c.state())
	for _, name := range append(append([]string{}, forwarded...), c.config.PassEnv...) {
		if name == "PATH" {
			continue
		}
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// state is the agent's own directory inside the home (Spec.State, such as .claude): the
// sign-in and everything else the agent may write between runs.
func (c *Runner) state() string { return filepath.Join(c.config.Home, c.config.Spec.State) }

// sandboxed wraps the agent's argv in the bubblewrap sandbox for one run: the home
// read-only but for the state directory, the resolved executable directory, and the
// run's workspace, output and temp directories.
func (c *Runner) sandboxed(workspaceDir, outDir, tempDir string) []string {
	return sandbox.Agent(c.config.Home, c.state(), filepath.Dir(c.exe), workspaceDir, outDir, tempDir)
}

// output is the report an agent returns. Identity is deliberately absent: Diffuse
// attaches the pinned identity itself so an agent cannot forge or omit it.
type output struct {
	Outcome       report.Outcome   `json:"outcome"`
	ReviewedFiles []string         `json:"reviewed_files"`
	Reason        string           `json:"reason"`
	Findings      []report.Finding `json:"findings"`
}

// Run materializes the admitted source, runs the agent once and returns its
// validated-shape report, Concluded once its final message decoded as one. Failures
// are terminal reports, never panics or errors.
func (c *Runner) Run(parent context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) engine.Result {
	started := time.Now()
	result := engine.Result{Profile: c.profile}
	finish := func(outcome report.Outcome, reason string, findings []report.Finding, reviewed []string) engine.Result {
		result.Report = report.Report{Identity: request.Identity, Outcome: outcome, Reason: reason, Findings: findings, ReviewedFiles: reviewed}
		if result.Report.Findings == nil {
			result.Report.Findings = []report.Finding{}
		}
		if result.Report.ReviewedFiles == nil {
			result.Report.ReviewedFiles = []string{}
		}
		result.Stats.ElapsedMillis = time.Since(started).Milliseconds()
		return result
	}
	work, err := os.MkdirTemp("", "diffuse-agent-")
	if err != nil {
		return finish(report.Failed, "Could not create the agent workspace", nil, nil)
	}
	defer os.RemoveAll(work)
	if work, err = filepath.EvalSymlinks(work); err != nil {
		return finish(report.Failed, "Could not create the agent workspace", nil, nil)
	}
	workspaceDir := filepath.Join(work, "ws")
	outDir := filepath.Join(work, "out")
	tempDir := filepath.Join(work, "tmp")
	for _, dir := range []string{workspaceDir, outDir, tempDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return finish(report.Failed, "Could not create the agent workspace", nil, nil)
		}
	}
	if err := source.Materialize(workspaceDir); err != nil {
		return finish(report.Failed, "Could not materialize the captured source", nil, nil)
	}
	if err := capture.WriteChange(workspaceDir, request, exclusions); err != nil {
		return finish(report.Failed, "Could not write the change description", nil, nil)
	}
	outputFile := filepath.Join(outDir, "last-message.txt")
	ctx, cancel := context.WithTimeout(parent, c.config.Timeout)
	defer cancel()
	argv := append([]string{c.exe}, c.config.Spec.Arguments(c.config.Model, workspaceDir, outputFile, c.sandbox == "bwrap")...)
	if c.sandbox == "bwrap" {
		argv = append(c.sandboxed(workspaceDir, outDir, tempDir), argv...)
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = workspaceDir
	cmd.Env = c.environment(tempDir)
	cmd.Stdin = strings.NewReader(Prompt)
	stdout := &boundedBuffer{remaining: maxOutputBytes}
	cmd.Stdout = stdout
	stderr := &engine.Tail{}
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	exit := "0"
	if err != nil {
		exit = err.Error()
	}
	result.Log = fmt.Sprintf("$ %s\n%s\nexit: %s\n", strings.Join(argv, " "), stderr, exit)
	if parent.Err() != nil {
		return finish(report.Cancelled, "Review cancelled", nil, nil)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return finish(report.Failed, "The agent exceeded its time budget", nil, nil)
	}
	if stdout.exceeded {
		return finish(report.Failed, "The agent produced more output than allowed", nil, nil)
	}
	if err != nil {
		return finish(report.Failed, "The agent exited with an error; check that it is signed in (diffuse setup)", nil, nil)
	}
	text := stdout.buffer.Bytes()
	if c.config.Spec.OutputFile {
		if text, err = readBounded(outputFile); err != nil {
			return finish(report.Failed, "The agent returned no final message", nil, nil)
		}
	}
	rep, err := parse(text)
	if err != nil {
		result.Log += "\nfinal message:\n" + string(text[:min(len(text), engine.MaxLog)]) + "\n"
		return finish(report.Failed, "The agent did not return a valid report", nil, nil)
	}
	result.Concluded = true
	return finish(rep.Outcome, rep.Reason, rep.Findings, rep.ReviewedFiles)
}

// parse extracts the single JSON object from an agent's final message, tolerating
// surrounding prose or a Markdown fence, and rejects unknown fields and bad outcomes.
func parse(text []byte) (output, error) {
	start, end := bytes.IndexByte(text, '{'), bytes.LastIndexByte(text, '}')
	if start < 0 || end < start {
		return output{}, errors.New("no JSON object")
	}
	var rep output
	decoder := json.NewDecoder(bytes.NewReader(text[start : end+1]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rep); err != nil {
		return output{}, err
	}
	if rep.Outcome != report.Completed && rep.Outcome != report.Partial {
		return output{}, errors.New("outcome must be completed or partial")
	}
	return rep, nil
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
