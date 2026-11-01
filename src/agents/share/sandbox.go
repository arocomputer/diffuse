package share

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// forwarded are always passed through so the agent can reach its provider through
// a proxy and verify TLS, with locale preserved. Extra variables must be named in
// PassEnv; PATH is always constructed by Diffuse.
var forwarded = []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR", "LANG", "LC_ALL"}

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

// systemMounts are the bubblewrap arguments every sandbox starts from: the system
// tools and runtimes and the alternatives, DNS, TLS, user and loader entries of /etc,
// all read-only, with merged-usr symlinks preserved. Everything else a sandbox sees is
// added by its caller.
func systemMounts() []string {
	var args []string
	for _, dir := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib64"} {
		if target, err := os.Readlink(dir); err == nil {
			args = append(args, "--symlink", target, dir)
		} else {
			args = append(args, "--ro-bind-try", dir, dir)
		}
	}
	for _, name := range []string{"alternatives", "resolv.conf", "hosts", "nsswitch.conf", "ssl", "ca-certificates", "pki/tls", "pki/ca-trust", "passwd", "group", "localtime", "ld.so.cache"} {
		path := filepath.Join("/etc", name)
		args = append(args, "--ro-bind-try", path, path)
	}
	return append(args, "--ro-bind-try", "/var/lib/ca-certificates", "/var/lib/ca-certificates")
}

// bubblewrap exposes only the system mounts, fresh proc/dev/tmp mounts, the agent's
// home and executable directory, and this run's workspace/output/temp directories.
// Host binds are read-only except the agent's state directory, output and temp. The
// home itself is read-only, so the launcher the next run resolves (bin, or a symlink
// standing in for it) cannot be unlinked or renamed by the agent and replaced with its
// own; the executable directory is bound read-only after it in case it lies elsewhere.
// Every bound path is symlink-resolved by the caller, so no alias of a writable
// directory reaches either one writable. Other host paths are absent. Network stays
// shared to reach the model provider.
func (c *Runner) bubblewrap(workspaceDir, outDir, tempDir string) []string {
	args := []string{"bwrap", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--die-with-parent", "--new-session", "--cap-drop", "ALL"}
	args = append(args, systemMounts()...)
	args = append(args, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--ro-bind", c.config.Home, c.config.Home,
		"--bind", c.state(), c.state(),
		"--ro-bind", filepath.Dir(c.exe), filepath.Dir(c.exe),
		"--ro-bind", workspaceDir, workspaceDir,
		"--bind", outDir, outDir, "--bind", tempDir, tempDir,
		"--remount-ro", "/", "--chdir", workspaceDir, "--")
	return args
}

// Shell runs commands a model chose, for the diffuse reviewer's bash tool, each inside
// its own bubblewrap sandbox: the system mounts read-only, the frozen review directory
// read-only at its own path, a fresh /tmp, and nothing else. There is no network
// namespace but the sandbox's own, no operator home, environment or provider key, and
// nothing the command can write that outlives it. NewShell proves this works on the
// host before any command runs.
type Shell struct {
	bwrap string
}

// MaxCommandOutput bounds what one command returns, stdout and stderr together.
const MaxCommandOutput = 64 << 10

// Output is what one command produced and how it ended. Text is stdout and stderr
// interleaved, cut at MaxCommandOutput bytes (Truncated); a command over its time
// limit is killed with its process group (TimedOut). Exit is the exit status, or -1
// when the command was killed or could not start.
type Output struct {
	Text      string
	Truncated bool
	TimedOut  bool
	Exit      int
}

// NewShell finds bubblewrap and runs one trivial command through it exactly the way a
// review would, so a host where namespaces are unavailable is found out now rather
// than mid-review. The error says why there is no shell.
func NewShell(ctx context.Context) (*Shell, error) {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, errors.New("bubblewrap is not installed")
	}
	dir, err := os.MkdirTemp("", "diffuse-shell-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	shell := &Shell{bwrap: bwrap}
	if out := shell.Run(ctx, dir, "true", 10*time.Second); out.Exit != 0 {
		return nil, fmt.Errorf("bubblewrap cannot start a sandbox here (%s)", firstLine(out.Text, nil, "no output"))
	}
	return shell, nil
}

// Run runs command with /bin/sh -c in dir, which must be symlink-resolved, for at most
// timeout. It never returns an error: a command that fails, is killed or cannot start
// is described by the Output, since the model is expected to read it and go on.
func (sh *Shell) Run(ctx context.Context, dir, command string, timeout time.Duration) Output {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	argv := []string{sh.bwrap, "--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL"}
	argv = append(argv, systemMounts()...)
	argv = append(argv, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--ro-bind", dir, dir, "--remount-ro", "/", "--chdir", dir, "--", "/bin/sh", "-c", command)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp", "LC_ALL=C"}
	out := &commandOutput{stop: cancel}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	result := Output{Text: out.buffer.String(), Truncated: out.truncated, Exit: -1}
	result.TimedOut = !out.truncated && errors.Is(ctx.Err(), context.DeadlineExceeded)
	var exit *exec.ExitError
	switch {
	case err == nil:
		result.Exit = 0
	case errors.As(err, &exit) && !result.Truncated && !result.TimedOut:
		result.Exit = exit.ExitCode()
	}
	return result
}

// commandOutput keeps the first MaxCommandOutput bytes a command writes and stops the
// command once it has written more: what it had to say is already in hand.
type commandOutput struct {
	buffer    bytes.Buffer
	truncated bool
	stop      func()
}

func (o *commandOutput) Write(p []byte) (int, error) {
	room := MaxCommandOutput - o.buffer.Len()
	if len(p) > room {
		o.buffer.Write(p[:room])
		if !o.truncated {
			o.truncated = true
			o.stop()
		}
		return len(p), nil
	}
	return o.buffer.Write(p)
}
