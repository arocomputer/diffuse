package sandbox

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// TestAgentOptionalSystemMounts keeps tool and TLS symlink targets available
// read-only, without requiring either distribution's paths on the test host.
func TestAgentOptionalSystemMounts(t *testing.T) {
	args := Agent("", "", "", "", "", "")
	for _, path := range []string{"/etc/alternatives", "/var/lib/ca-certificates"} {
		t.Run(path, func(t *testing.T) {
			for i := 0; i+2 < len(args); i++ {
				if args[i] == "--ro-bind-try" && args[i+1] == path && args[i+2] == path {
					return
				}
			}
			t.Fatalf("missing optional read-only mount for %s", path)
		})
	}
}

// sentinelSystemMount returns the system mount that would expose or mask a
// sentinel, excluding per-run binds which are children of the sentinel parent.
func sentinelSystemMount(parent string) string {
	args := Agent("", "", "", "", "", "")
	for i, arg := range args {
		var root string
		switch arg {
		case "--ro-bind-try", "--symlink":
			root = args[i+2]
		case "--proc", "--dev", "--tmpfs":
			root = args[i+1]
		default:
			continue
		}
		if parent == root || strings.HasPrefix(parent, root+"/") {
			return root
		}
	}
	return ""
}

// TestSentinelSystemMount rejects allowlisted checkouts without rejecting siblings.
func TestSentinelSystemMount(t *testing.T) {
	for _, parent := range []string{"/usr", "/usr/local/src/repo", "/bin/repo", "/sbin/repo", "/lib/repo", "/lib64/repo", "/etc/ssl/repo", "/etc/alternatives/repo", "/var/lib/ca-certificates/repo", "/tmp/repo", "/proc/repo", "/dev/repo"} {
		if sentinelSystemMount(parent) == "" {
			t.Errorf("sentinel under %s would not test the allowlist", parent)
		}
	}
	for _, parent := range []string{"/home/operator/repo", "/usr-local/repo", "/etc/private/repo", "/var/lib/ca-certificates-private/repo", "/tmp-other/repo"} {
		if root := sentinelSystemMount(parent); root != "" {
			t.Errorf("sentinel under %s incorrectly matched %s", parent, root)
		}
	}
}

// sandboxParent returns a resolved directory beside the checkout, outside every system
// mount, for a real bubblewrap run; it skips the test where bubblewrap cannot run.
func sandboxParent(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap not installed")
	}
	if err := exec.Command("bwrap", "--ro-bind", "/", "/", "true").Run(); err != nil {
		t.Skip("unprivileged namespaces unavailable: ", err)
	}
	parent, err := os.MkdirTemp(".", ".sandbox-sentinel-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(parent) })
	parent, err = filepath.Abs(parent)
	if err != nil {
		t.Fatal(err)
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	if root := sentinelSystemMount(parent); root != "" {
		t.Skipf("checkout must be outside system mount %s to test the host allowlist", root)
	}
	return parent
}

// workspace materializes a two-file change (code.go changed, gone.go deleted) into a
// resolved temporary directory, the way the bash tool sees a review.
func workspace(t *testing.T) string {
	t.Helper()
	request := report.Request{
		Identity:     report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)},
		ChangedFiles: []string{"code.go", "gone.go"},
		Lines:        []report.ChangedLine{{Path: "code.go", Line: 2, Text: "\treturn a - b"}},
	}
	source := capture.NewSource(capture.Snapshot{
		Files:     map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a - b\n}\n")}},
		BaseFiles: map[string]capture.File{"code.go": {Mode: "100644", Content: []byte("func add(a, b int) int {\n\treturn a + b\n}\n")}, "gone.go": {Mode: "100644", Content: []byte("package old\n")}},
		Diffs:     map[string]string{"code.go": "--- a/code.go\n+++ b/code.go\n@@ -1,3 +1,3 @@\n func add(a, b int) int {\n-\treturn a + b\n+\treturn a - b\n }\n", "gone.go": "--- a/gone.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-package old\n"},
	})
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

// The output bound holds without a sandbox: the first 64 KiB are kept, the command is
// stopped once, and later writes are dropped rather than failed.
func TestOutputIsCutAtTheLimitAndTheCommandStopped(t *testing.T) {
	stopped := false
	out := &commandOutput{stop: func() { stopped = true }}
	if n, err := out.Write([]byte(strings.Repeat("x", MaxCommandOutput+5))); err != nil || n != MaxCommandOutput+5 || !stopped || !out.truncated || out.buffer.Len() != MaxCommandOutput {
		t.Fatalf("truncation: n=%d err=%v stopped=%v", n, err, stopped)
	}
	if _, err := out.Write([]byte("more")); err != nil || out.buffer.Len() != MaxCommandOutput {
		t.Fatal("writes after truncation must be dropped, not fail")
	}
}
