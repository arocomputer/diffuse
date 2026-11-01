package share

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Login runs the agent's own sign-in (Spec.Login) with HOME and the agent's config
// directory pointed at config.Home, so credentials land in Diffuse's private agent
// directory and never in the operator's real one. Extra arguments go to the agent's
// command unchanged (for example --device-auth on a machine without a browser).
// Diffuse never reads or stores the credential itself.
func Login(ctx context.Context, config Config, extra []string, stdin io.Reader, stdout, stderr io.Writer) error {
	config.Sandbox = "none" // Interactive sign-in needs a browser and a terminal.
	client, err := NewRunner(config)
	if err != nil {
		return err
	}
	args := append(append([]string{}, config.Spec.Login...), extra...)
	cmd := exec.CommandContext(ctx, client.exe, args...)
	cmd.Env = client.environment(os.TempDir())
	for _, name := range []string{"TERM", "DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "BROWSER", "DBUS_SESSION_BUS_ADDRESS"} {
		if value, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// Check is one pre-flight result from Doctor.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Doctor verifies, without calling a model, that the configured agent can start the
// way a review starts it: executable and sandbox present, the agent runs inside the
// same sandbox and environment, and it is signed in.
func Doctor(ctx context.Context, config Config) []Check {
	client, err := NewRunner(config)
	if err != nil {
		return []Check{{"configuration", false, err.Error()}}
	}
	checks := []Check{{"configuration", true, fmt.Sprintf("%s at %s, sandbox %s", config.Spec.Kind, client.exe, client.sandbox)}}
	version, err := client.probe(ctx, "--version")
	checks = append(checks, Check{"starts in the sandbox", err == nil, firstLine(version, err, "the agent did not start inside the sandbox; try sandbox = \"none\" to compare")})
	if err != nil {
		return checks
	}
	out, err := client.probe(ctx, config.Spec.Status...)
	detail := firstLine(out, err, "")
	if err != nil {
		detail = "not signed in; run 'diffuse setup'"
	}
	return append(checks, Check{"signed in", err == nil, detail})
}

// SignedIn reports whether the agent has a valid login in config.Home, asking the
// agent itself (Spec.Status) inside the review sandbox.
func SignedIn(ctx context.Context, config Config) (bool, error) {
	client, err := NewRunner(config)
	if err != nil {
		return false, err
	}
	_, err = client.probe(ctx, config.Spec.Status...)
	return err == nil, nil
}

// probe runs the agent with arguments in the review sandbox and returns its output.
func (c *Runner) probe(ctx context.Context, args ...string) (string, error) {
	work, err := os.MkdirTemp("", "diffuse-doctor-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	if work, err = filepath.EvalSymlinks(work); err != nil {
		return "", err
	}
	dirs := map[string]string{"ws": "", "out": "", "tmp": ""}
	for name := range dirs {
		dirs[name] = filepath.Join(work, name)
		if err := os.MkdirAll(dirs[name], 0o700); err != nil {
			return "", err
		}
	}
	argv := append([]string{c.exe}, args...)
	if c.sandbox == "bwrap" {
		argv = append(c.bubblewrap(dirs["ws"], dirs["out"], dirs["tmp"]), argv...)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dirs["ws"]
	cmd.Env = c.environment(dirs["tmp"])
	out := &boundedBuffer{remaining: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	err = cmd.Run()
	return out.buffer.String(), err
}

// firstLine returns the first non-empty line of output, or fallback when the probe
// failed or printed nothing. Output is short and the agent's own, not repository data.
func firstLine(output string, err error, fallback string) string {
	if err != nil {
		return fallback
	}
	for _, line := range strings.Split(output, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "WARNING:") {
			return line
		}
	}
	return fallback
}
