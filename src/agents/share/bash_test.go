package share

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/capture"
)

// workspace materializes the two-file change into a resolved temporary directory.
func workspace(t *testing.T) string {
	t.Helper()
	request, source := toolsChange()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Materialize(dir); err != nil {
		t.Fatal(err)
	}
	if err := capture.WriteChange(dir, request, nil); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestShellReadsOnlyTheWorkspaceWithoutNetworkOrEnvironment runs real commands in the
// real sandbox: the copy is readable and not writable, a sentinel beside the checkout
// is not, the operator's environment is gone, the network namespace is the sandbox's
// own, and a command over its time limit is killed.
func TestShellReadsOnlyTheWorkspaceWithoutNetworkOrEnvironment(t *testing.T) {
	parent := sandboxParent(t)
	shell, err := NewShell(context.Background())
	if err != nil {
		t.Skip(err)
	}
	sentinel := filepath.Join(parent, "secret")
	if err := os.WriteFile(sentinel, []byte("synthetic sentinel"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_TEST_CANARY", "leak")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := fmt.Sprintf("%04X", listener.Addr().(*net.TCPAddr).Port)
	if data, err := os.ReadFile("/proc/net/tcp"); err != nil || !strings.Contains(string(data), ":"+port+" ") {
		t.Skipf("the host does not list its listener in /proc/net/tcp: %v", err)
	}
	dir := workspace(t)
	ctx := context.Background()
	run := func(command string) Output { return shell.Run(ctx, dir, command, 10*time.Second) }
	if out := run("cat head/code.go && cat base/gone.go && grep -c 'return a - b' change.diff && cat change.json"); out.Exit != 0 || !strings.Contains(out.Text, "return a - b") || !strings.Contains(out.Text, "package old") || !strings.Contains(out.Text, "\n1\n") || !strings.Contains(out.Text, `"changed_files"`) {
		t.Fatalf("workspace read: %+v", out)
	}
	for command, want := range map[string]string{
		"cat " + sentinel + " 2>&1; echo status=$?": "status=1",
		"echo x > head/new":                         "Read-only file system",
		"echo x > /planted":                         "Read-only file system",
		"env | grep -c CANARY; echo HOME=$HOME":     "0\nHOME=/tmp",
		"grep -c ':" + port + " ' /proc/net/tcp":    "0",
	} {
		if out := run(command); !strings.Contains(out.Text, want) || strings.Contains(out.Text, "synthetic sentinel") {
			t.Errorf("%s: %+v, want %q", command, out, want)
		}
	}
	started := time.Now()
	if out := shell.Run(ctx, dir, "sleep 20; echo late", time.Second); !out.TimedOut || out.Exit != -1 || strings.Contains(out.Text, "late") || time.Since(started) > 5*time.Second {
		t.Fatalf("timeout: %+v after %v", out, time.Since(started))
	}
	if out := run("yes | head -c 200000; sleep 5; echo tail"); !out.Truncated || len(out.Text) != MaxCommandOutput || strings.Contains(out.Text, "tail") || out.Exit != -1 {
		t.Fatalf("output bound: truncated=%v len=%d exit=%d", out.Truncated, len(out.Text), out.Exit)
	}
	if out := run("exit 3"); out.Exit != 3 || out.Text != "" {
		t.Fatalf("exit status: %+v", out)
	}
}

// The tool's bounds hold without a sandbox: the output is cut at 64 KiB with a note
// and the command stopped, and timeout_seconds is 0 for the default or 1 to 120.
func TestBashToolBoundsOutputAndTimeout(t *testing.T) {
	stopped := false
	out := &commandOutput{stop: func() { stopped = true }}
	if n, err := out.Write([]byte(strings.Repeat("x", MaxCommandOutput+5))); err != nil || n != MaxCommandOutput+5 || !stopped || !out.truncated || out.buffer.Len() != MaxCommandOutput {
		t.Fatalf("truncation: n=%d err=%v stopped=%v", n, err, stopped)
	}
	if _, err := out.Write([]byte("more")); err != nil || out.buffer.Len() != MaxCommandOutput {
		t.Fatal("writes after truncation must be dropped, not fail")
	}
	for seconds, want := range map[int]time.Duration{0: 30 * time.Second, 1: time.Second, 120: 120 * time.Second, 121: 0, -1: 0} {
		timeout, err := commandTimeout(seconds)
		if timeout != want || (err == nil) != (want != 0) {
			t.Errorf("commandTimeout(%d) = %v, %v", seconds, timeout, err)
		}
	}
	request, source := toolsChange()
	s := NewSession(source, request, nil, Limits{}, nil)
	s.UseBash(&Shell{}, t.TempDir())
	reject(t, s, "bash", `{"command":"ls","timeout_seconds":121}`, "timeout_seconds must be 0 (meaning 30) or 1 to 120")
	reject(t, s, "bash", `{"command":"  ","timeout_seconds":0}`, "command must not be empty")
	reject(t, s, "bash", `{"command":"ls","timeout_seconds":"soon"}`, "bash takes command and timeout_seconds")
	if result := toolsCall(t, s, "bash", `{"command":"ls","timeout_seconds":0}`); result.IsError || result.Text != "[the command did not complete]" {
		t.Fatalf("a shell that cannot start must say so, not refuse: %+v", result)
	}
}
