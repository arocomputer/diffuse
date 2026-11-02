package share

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func agentChange() (report.Request, *capture.Source) {
	identity := report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}
	request := report.Request{Identity: identity, ChangedFiles: []string{"a.go"}, Lines: []report.ChangedLine{{Path: "a.go", Line: 1, Text: "after"}}}
	source := capture.NewSource(capture.Snapshot{
		Files:     map[string]capture.File{"a.go": {Mode: "100644", Content: []byte("after\n")}},
		BaseFiles: map[string]capture.File{"a.go": {Mode: "100644", Content: []byte("before\n")}},
		Diffs:     map[string]string{"a.go": "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-before\n+after\n"},
	})
	return request, source
}

// standIn is a spec shaped like Claude Code's, without pins: the prompt on stdin, the
// final message on stdout and the state in .claude, which is all a shell-script agent
// has to honor. It keeps these tests independent of the real spec packages.
func standIn() Spec {
	return Spec{Kind: "claude", Label: "Stand-in", Binary: "claude", State: ".claude", StateEnv: "CLAUDE_CONFIG_DIR",
		Arguments: func(string, string, string, bool) []string { return nil }, Login: []string{"auth", "login"}, Status: []string{"auth", "status"}}
}

// script builds a runner whose agent is a shell script running body, with no sandbox.
func script(t *testing.T, body string, mutate ...func(*Config)) *Runner {
	t.Helper()
	executable := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := Config{Spec: standIn(), Executable: executable, Home: filepath.Join(t.TempDir(), "home"), Sandbox: "none", Timeout: 10 * time.Second}
	for _, m := range mutate {
		m(&config)
	}
	client, err := NewRunner(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

const completed = `printf '%s' '{"outcome":"completed","reviewed_files":["a.go"],"reason":"","findings":[{"path":"a.go","line":1,"title":"t","body":"b","evidence":"after"}]}'`

// The stand-in reads the shared brief from stdin and the diff from change.diff beside
// the copies, then answers with the JSON object the brief asks for.
func TestRunReadsMaterializedSourceAndAttachesThePinnedIdentity(t *testing.T) {
	request, source := agentChange()
	client := script(t, `brief=$(cat); case "$brief" in *'<what-to-report>'*'Return exactly one JSON object'*) ;; *) exit 9;; esac
test "$(cat head/a.go)" = after && test "$(cat base/a.go)" = before && grep -q '"a.go"' change.json && grep -q '^+after$' change.diff && `+completed)
	result := client.Run(context.Background(), request, source, nil)
	if !result.Concluded || result.Report.Outcome != report.Completed || len(result.Report.Findings) != 1 {
		t.Fatalf("report = %+v (concluded %v)", result.Report, result.Concluded)
	}
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidAgentOutputBecomesAFailedReportNeverAFinding(t *testing.T) {
	request, source := agentChange()
	for name, body := range map[string]string{
		"prose":     `echo no json here`,
		"unknown":   `echo '{"outcome":"completed","reviewed_files":[],"reason":"","findings":[],"extra":1}'`,
		"outcome":   `echo '{"outcome":"failed","reviewed_files":[],"reason":"x","findings":[]}'`,
		"identity":  `echo '{"identity":{},"outcome":"completed","reviewed_files":[],"reason":"","findings":[]}'`,
		"exit code": completed + `; exit 3`,
	} {
		if result := script(t, body).Run(context.Background(), request, source, nil); result.Concluded || result.Report.Outcome != report.Failed || len(result.Report.Findings) != 0 {
			t.Errorf("%s: %+v", name, result.Report)
		}
	}
}

func TestFencedAndSurroundedJSONIsAccepted(t *testing.T) {
	request, source := agentChange()
	fence := "```"
	client := script(t, "printf 'Here you go:\\n"+fence+"json\\n'; "+completed+"; printf '\\n"+fence+"\\n'")
	if rep := client.Run(context.Background(), request, source, nil).Report; rep.Outcome != report.Completed {
		t.Fatalf("report = %+v", rep)
	}
}

func TestTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	request, source := agentChange()
	marker := filepath.Join(t.TempDir(), "survived")
	client := script(t, `(sleep 4; touch `+marker+`) & sleep 30`, func(c *Config) { c.Timeout = time.Second })
	started := time.Now()
	rep := client.Run(context.Background(), request, source, nil).Report
	if rep.Outcome != report.Failed || !strings.Contains(rep.Reason, "time budget") || time.Since(started) > 4*time.Second {
		t.Fatalf("report = %+v after %v", rep, time.Since(started))
	}
	time.Sleep(4500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a descendant process outlived the timeout")
	}
}

func TestCancellationAndOutputLimit(t *testing.T) {
	request, source := agentChange()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	if rep := script(t, `sleep 30`).Run(ctx, request, source, nil).Report; rep.Outcome != report.Cancelled {
		t.Fatalf("cancel: %+v", rep)
	}
	if rep := script(t, `yes`).Run(context.Background(), request, source, nil).Report; rep.Outcome != report.Failed || !strings.Contains(rep.Reason, "more output") {
		t.Fatalf("limit: %+v", rep)
	}
}

func TestNewRejectsUnsafeOrIncompleteConfiguration(t *testing.T) {
	home := t.TempDir()
	for name, config := range map[string]Config{
		"spec":     {Executable: "sh", Home: home, Sandbox: "none"},
		"missing":  {Spec: standIn(), Executable: "diffuse-no-such-program", Home: home, Sandbox: "none"},
		"relative": {Spec: standIn(), Executable: "sh", Home: "rel", Sandbox: "none"},
		"env name": {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "none", PassEnv: []string{"A=B"}},
		"sandbox":  {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "docker"},
		"timeout":  {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "none", Timeout: 1500 * time.Millisecond},
		"model":    {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "none", Model: "bad model"},
	} {
		if _, err := NewRunner(config); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestProfileDigestChangesWithSandboxAndModelAndIsOtherwiseStable(t *testing.T) {
	a := script(t, `true`)
	b := script(t, `true`, func(c *Config) { c.Model = "m" })
	if a.Profile().Digest == b.Profile().Digest || a.Profile().Digest != script(t, `true`).Profile().Digest {
		t.Fatal("digest must identify the model, and be stable for the same settings")
	}
}

func TestNewCreatesThePrivateHomeAndStateDirectory(t *testing.T) {
	client := script(t, `true`)
	for _, name := range []string{"", client.config.Spec.State} {
		info, err := os.Stat(filepath.Join(client.config.Home, name))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("%q: %v %v", name, info, err)
		}
	}
}

func TestAgentEnvironmentIsScrubbedAndHomeIsThePrivateDirectory(t *testing.T) {
	t.Setenv("DIFFUSE_TEST_CANARY", "leak")
	t.Setenv("DIFFUSE_TEST_ALLOWED", "ok")
	request, source := agentChange()
	client := script(t, `printf '{"outcome":"partial","reviewed_files":[],"reason":"HOME=%s ALLOWED=%s CANARY=%s","findings":[]}' "$HOME" "$DIFFUSE_TEST_ALLOWED" "$DIFFUSE_TEST_CANARY"`, func(c *Config) { c.PassEnv = []string{"DIFFUSE_TEST_ALLOWED"} })
	reason := client.Run(context.Background(), request, source, nil).Report.Reason
	if !strings.Contains(reason, "HOME="+client.config.Home) || !strings.Contains(reason, "ALLOWED=ok") || strings.Contains(reason, "leak") {
		t.Fatalf("environment leaked or was misconfigured: %q", reason)
	}
}

func TestSandboxIsRequiredUnlessDisabledExplicitly(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // No bwrap; the only reachable program is none.
	if _, err := NewRunner(Config{Spec: standIn(), Executable: "/bin/sh", Home: t.TempDir()}); err == nil || !strings.Contains(err.Error(), `sandbox = "none"`) {
		t.Fatalf("error = %v", err)
	}
}

// sentinelSystemMount returns the system mount that would expose or mask a
// sentinel, excluding per-run binds which are children of the sentinel parent.
func sentinelSystemMount(parent string) string {
	args := (&Runner{}).sandboxed("", "", "")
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

// TestExtraCertificateEnvironmentRequiresPassEnv pins the configuration example:
// Node's extra certificate variable is forwarded only when explicitly requested.
func TestExtraCertificateEnvironmentRequiresPassEnv(t *testing.T) {
	t.Setenv("NODE_EXTRA_CA_CERTS", "/usr/local/share/ca-certificates/extra.pem")
	client := &Runner{}
	for _, pass := range []bool{false, true} {
		if pass {
			client.config.PassEnv = []string{"NODE_EXTRA_CA_CERTS"}
		}
		found := false
		for _, entry := range client.environment("") {
			if entry == "NODE_EXTRA_CA_CERTS=/usr/local/share/ca-certificates/extra.pem" {
				found = true
			}
		}
		if found != pass {
			t.Errorf("NODE_EXTRA_CA_CERTS forwarded = %v, pass_env enabled = %v", found, pass)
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

// TestBubblewrapAllowsOnlyRuntimeAndRunFiles checks the real filesystem boundary,
// including a home PATH directory and a host directory outside system mounts.
func TestBubblewrapAllowsOnlyRuntimeAndRunFiles(t *testing.T) {
	parent := sandboxParent(t)
	operatorHome := filepath.Join(parent, "operator")
	operatorBin := filepath.Join(operatorHome, ".local", "bin")
	agentHome := filepath.Join(parent, "agent")
	agentBin := filepath.Join(agentHome, "bin")
	other := filepath.Join(parent, "host-data")
	launcher := filepath.Join(parent, "launcher")
	for _, dir := range []string{operatorBin, agentBin, other, launcher} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	secrets := []string{filepath.Join(operatorBin, "secret"), filepath.Join(other, "secret")}
	for _, path := range secrets {
		if err := os.WriteFile(path, []byte("synthetic sentinel"), 0o644); err != nil {
			t.Fatal(err)
		}
		if data, err := exec.Command("/bin/cat", path).Output(); err != nil || string(data) != "synthetic sentinel" {
			t.Fatalf("plain process cannot read sentinel: %v", err)
		}
	}
	t.Setenv("HOME", operatorHome)
	t.Setenv("PATH", operatorBin+":"+os.Getenv("PATH"))
	t.Setenv("DIFFUSE_TEST_HOME_SECRET", secrets[0])
	t.Setenv("DIFFUSE_TEST_HOST_SECRET", secrets[1])
	body := `#!/bin/sh
set -eu
if cat "$DIFFUSE_TEST_HOME_SECRET" >/dev/null 2>&1; then exit 11; fi
if cat "$DIFFUSE_TEST_HOST_SECRET" >/dev/null 2>&1; then exit 12; fi
test "$(sh -c 'cat head/a.go')" = after
test "$(cat base/a.go)" = before
if (echo x > write-test) 2>/dev/null; then exit 13; fi
if test -w "$0"; then exit 14; fi
echo state > "$HOME/.claude/state"
echo scratch > "$TMPDIR/scratch"
printf '%s' '{"outcome":"partial","reviewed_files":[],"reason":"allowlist-ok","findings":[]}'
`
	executable := filepath.Join(agentBin, "claude")
	if err := os.WriteFile(executable, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(launcher, "claude")
	if err := os.Symlink(executable, link); err != nil {
		t.Fatal(err)
	}
	client, err := NewRunner(Config{Spec: standIn(), Executable: link, Home: agentHome, Sandbox: "bwrap",
		PassEnv: []string{"DIFFUSE_TEST_HOME_SECRET", "DIFFUSE_TEST_HOST_SECRET"}})
	if err != nil {
		t.Fatal(err)
	}
	request, source := agentChange()
	if report := client.Run(context.Background(), request, source, nil).Report; report.Reason != "allowlist-ok" {
		t.Fatalf("sandbox report = %+v", report)
	}
}

// TestSymlinkedHomeCannotReachTheExecutableWritable runs the agent with a home that
// is a symlink, the way a relocated ~/.diffuse is. The home is bound at its real path
// only, read-only but for the state directory; it must not be bound again, writable,
// under the symlink's name, or the agent could replace its own binary.
func TestSymlinkedHomeCannotReachTheExecutableWritable(t *testing.T) {
	parent := sandboxParent(t)
	realHome := filepath.Join(parent, "state")
	linkHome := filepath.Join(parent, "agent")
	if err := os.MkdirAll(filepath.Join(realHome, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realHome, linkHome); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_TEST_LINK_HOME", linkHome)
	t.Setenv("DIFFUSE_TEST_REAL_HOME", realHome)
	body := `#!/bin/sh
set -eu
for home in "$HOME" "$DIFFUSE_TEST_LINK_HOME" "$DIFFUSE_TEST_REAL_HOME"; do
  if (echo x > "$home/bin/claude") 2>/dev/null; then exit 21; fi
  if (rm "$home/bin/claude") 2>/dev/null; then exit 22; fi
done
echo state > "$HOME/.claude/state"
printf '%s' '{"outcome":"partial","reviewed_files":[],"reason":"executable-ok","findings":[]}'
`
	if err := os.WriteFile(filepath.Join(realHome, "bin", "claude"), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	client, err := NewRunner(Config{Spec: standIn(), Executable: filepath.Join(linkHome, "bin", "claude"), Home: linkHome, Sandbox: "bwrap",
		PassEnv: []string{"DIFFUSE_TEST_LINK_HOME", "DIFFUSE_TEST_REAL_HOME"}})
	if err != nil {
		t.Fatal(err)
	}
	request, source := agentChange()
	if report := client.Run(context.Background(), request, source, nil).Report; report.Reason != "executable-ok" {
		t.Fatalf("sandbox report = %+v", report)
	}
	if data, err := os.ReadFile(filepath.Join(realHome, "bin", "claude")); err != nil || string(data) != body {
		t.Fatal("the agent replaced its executable")
	}
}

// TestLauncherSymlinkInTheHomeIsImmutable relocates the home's bin to another
// directory and leaves a symlink in its place, so the launcher Diffuse resolves on the
// next run (including the unsandboxed sign-in) is that symlink. The resolved directory
// is read-only, but the symlink lives in the home: the agent must not be able to unlink
// or rename it and plant a directory and executable of its own there, while its own
// state directory stays writable.
func TestLauncherSymlinkInTheHomeIsImmutable(t *testing.T) {
	parent := sandboxParent(t)
	home := filepath.Join(parent, "agent")
	relocated := filepath.Join(parent, "relocated-bin")
	if err := os.MkdirAll(relocated, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relocated, filepath.Join(home, "bin")); err != nil {
		t.Fatal(err)
	}
	body := `#!/bin/sh
set -eu
if (rm "$HOME/bin") 2>/dev/null; then exit 31; fi
if (mv "$HOME/bin" "$HOME/bin.old") 2>/dev/null; then exit 32; fi
if (mkdir "$HOME/planted") 2>/dev/null; then exit 33; fi
echo state > "$HOME/.claude/state"
printf '%s' '{"outcome":"partial","reviewed_files":[],"reason":"launcher-ok","findings":[]}'
`
	if err := os.WriteFile(filepath.Join(relocated, "claude"), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	client, err := NewRunner(Config{Spec: standIn(), Executable: filepath.Join(home, "bin", "claude"), Home: home, Sandbox: "bwrap"})
	if err != nil {
		t.Fatal(err)
	}
	request, source := agentChange()
	if report := client.Run(context.Background(), request, source, nil).Report; report.Reason != "launcher-ok" {
		t.Fatalf("sandbox report = %+v", report)
	}
	if target, err := os.Readlink(filepath.Join(home, "bin")); err != nil || target != relocated {
		t.Fatalf("the launcher symlink was replaced: %q %v", target, err)
	}
	if data, err := os.ReadFile(filepath.Join(home, ".claude", "state")); err != nil || string(data) != "state\n" {
		t.Fatalf("the state directory was not writable: %q %v", data, err)
	}
}

// TestAgentPathExcludesOperatorTools pins PATH even when explicitly forwarded.
func TestAgentPathExcludesOperatorTools(t *testing.T) {
	client := script(t, `printf '{"outcome":"partial","reviewed_files":[],"reason":"%s","findings":[]}' "$PATH"`,
		func(c *Config) { c.PassEnv = []string{"PATH"} })
	t.Setenv("PATH", "/operator/tools")
	request, source := agentChange()
	want := "/usr/local/bin:/usr/bin:/bin:" + filepath.Dir(client.exe)
	if report := client.Run(context.Background(), request, source, nil).Report; report.Reason != want {
		t.Fatalf("agent PATH = %q, want %q", report.Reason, want)
	}
}

// What the agent printed on stderr, with its command line and exit status, is kept as
// the run's log; a final message that was not a report is kept with it.
func TestWhatTheAgentPrintedIsKeptInTheLog(t *testing.T) {
	request, source := agentChange()
	log := script(t, `echo 'thinking out loud' >&2; `+completed).Run(context.Background(), request, source, nil).Log
	if !strings.HasPrefix(log, "$ ") || !strings.Contains(log, "thinking out loud\n") || !strings.HasSuffix(log, "exit: 0\n") {
		t.Fatalf("log = %q", log)
	}
	if log := script(t, `echo not a report`).Run(context.Background(), request, source, nil).Log; !strings.Contains(log, "final message:\nnot a report") {
		t.Fatalf("log = %q", log)
	}
}
