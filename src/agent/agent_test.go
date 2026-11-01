package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

func change() (core.ReviewRequest, *workspace.Source) {
	identity := core.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}
	request := core.ReviewRequest{Identity: identity, ChangedFiles: []string{"a.go"}, Lines: []core.ChangedLine{{Path: "a.go", Line: 1, Text: "after"}}}
	source := workspace.NewSource(workspace.Snapshot{
		Files:     map[string]workspace.File{"a.go": {Mode: "100644", Content: []byte("after\n")}},
		BaseFiles: map[string]workspace.File{"a.go": {Mode: "100644", Content: []byte("before\n")}},
	})
	return request, source
}

// script builds a command-kind client whose agent is a shell script, with no sandbox.
func script(t *testing.T, body string, mutate ...func(*Config)) *Client {
	t.Helper()
	config := Config{Kind: Command, Argv: []string{"sh", "-c", body}, Home: filepath.Join(t.TempDir(), "home"), Sandbox: "none", Timeout: 10 * time.Second}
	for _, m := range mutate {
		m(&config)
	}
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

const completed = `printf '%s' '{"outcome":"completed","reviewed_files":["a.go"],"reason":"","findings":[{"path":"a.go","line":1,"title":"t","body":"b","evidence":"after"}]}'`

func TestRunReadsMaterializedSourceAndAttachesThePinnedIdentity(t *testing.T) {
	request, source := change()
	client := script(t, `test "$(cat head/a.go)" = after && test "$(cat base/a.go)" = before && grep -q '"a.go"' change.json && `+completed)
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != core.Completed || len(result.Report.Findings) != 1 {
		t.Fatalf("report = %+v", result.Report)
	}
	if err := core.ValidateReport(request, result.Report); err != nil {
		t.Fatal(err)
	}
}

func TestAgentEnvironmentIsScrubbedAndHomeIsThePrivateDirectory(t *testing.T) {
	t.Setenv("DIFFUSE_TEST_CANARY", "leak")
	t.Setenv("DIFFUSE_TEST_ALLOWED", "ok")
	request, source := change()
	client := script(t, `printf '{"outcome":"partial","reviewed_files":[],"reason":"HOME=%s ALLOWED=%s CANARY=%s","findings":[]}' "$HOME" "$DIFFUSE_TEST_ALLOWED" "$DIFFUSE_TEST_CANARY"`, func(c *Config) { c.PassEnv = []string{"DIFFUSE_TEST_ALLOWED"} })
	reason := client.Run(context.Background(), request, source, nil).Report.Reason
	if !strings.Contains(reason, "HOME="+client.config.Home) || !strings.Contains(reason, "ALLOWED=ok") || strings.Contains(reason, "leak") {
		t.Fatalf("environment leaked or was misconfigured: %q", reason)
	}
}

func TestInvalidAgentOutputBecomesAFailedReportNeverAFinding(t *testing.T) {
	request, source := change()
	for name, body := range map[string]string{
		"prose":     `echo no json here`,
		"unknown":   `echo '{"outcome":"completed","reviewed_files":[],"reason":"","findings":[],"extra":1}'`,
		"outcome":   `echo '{"outcome":"failed","reviewed_files":[],"reason":"x","findings":[]}'`,
		"identity":  `echo '{"identity":{},"outcome":"completed","reviewed_files":[],"reason":"","findings":[]}'`,
		"exit code": completed + `; exit 3`,
	} {
		if report := script(t, body).Run(context.Background(), request, source, nil).Report; report.Outcome != core.Failed || len(report.Findings) != 0 {
			t.Errorf("%s: %+v", name, report)
		}
	}
}

func TestFencedAndSurroundedJSONIsAccepted(t *testing.T) {
	request, source := change()
	fence := "```"
	client := script(t, "printf 'Here you go:\\n"+fence+"json\\n'; "+completed+"; printf '\\n"+fence+"\\n'")
	if report := client.Run(context.Background(), request, source, nil).Report; report.Outcome != core.Completed {
		t.Fatalf("report = %+v", report)
	}
}

func TestTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	request, source := change()
	marker := filepath.Join(t.TempDir(), "survived")
	client := script(t, `(sleep 4; touch `+marker+`) & sleep 30`, func(c *Config) { c.Timeout = time.Second })
	started := time.Now()
	report := client.Run(context.Background(), request, source, nil).Report
	if report.Outcome != core.Failed || !strings.Contains(report.Reason, "time budget") || time.Since(started) > 4*time.Second {
		t.Fatalf("report = %+v after %v", report, time.Since(started))
	}
	time.Sleep(4500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a descendant process outlived the timeout")
	}
}

func TestCancellationAndOutputLimit(t *testing.T) {
	request, source := change()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	if report := script(t, `sleep 30`).Run(ctx, request, source, nil).Report; report.Outcome != core.Cancelled {
		t.Fatalf("cancel: %+v", report)
	}
	if report := script(t, `yes`).Run(context.Background(), request, source, nil).Report; report.Outcome != core.Failed || !strings.Contains(report.Reason, "more output") {
		t.Fatalf("limit: %+v", report)
	}
}

func TestNewRejectsUnsafeOrIncompleteConfiguration(t *testing.T) {
	home := t.TempDir()
	for name, config := range map[string]Config{
		"kind":       {Kind: "gpt", Home: home, Sandbox: "none"},
		"empty":      {Kind: Command, Home: home, Sandbox: "none"},
		"missing":    {Kind: Command, Argv: []string{"diffuse-no-such-program"}, Home: home, Sandbox: "none"},
		"relative":   {Kind: Command, Argv: []string{"sh"}, Home: "rel", Sandbox: "none"},
		"env name":   {Kind: Command, Argv: []string{"sh"}, Home: home, Sandbox: "none", PassEnv: []string{"A=B"}},
		"sandbox":    {Kind: Command, Argv: []string{"sh"}, Home: home, Sandbox: "docker"},
		"timeout":    {Kind: Command, Argv: []string{"sh"}, Home: home, Sandbox: "none", Timeout: 1500 * time.Millisecond},
		"vendor bin": {Kind: Claude, Executable: "diffuse-no-such-claude", Home: home, Sandbox: "none"},
	} {
		if _, err := New(config); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSandboxIsRequiredUnlessDisabledExplicitly(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // No bwrap; the only reachable program is none.
	if _, err := New(Config{Kind: Command, Argv: []string{"/bin/sh"}, Home: t.TempDir()}); err == nil || !strings.Contains(err.Error(), `sandbox = "none"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestProfileDigestChangesWithSandboxModelAndCommand(t *testing.T) {
	a := script(t, `true`)
	b := script(t, `false`)
	c := script(t, `true`, func(c *Config) { c.Model = "m" })
	if a.Profile().Digest == b.Profile().Digest || a.Profile().Digest == c.Profile().Digest || a.Profile().Digest != script(t, `true`).Profile().Digest {
		t.Fatal("digest must identify the command and model, and be stable")
	}
}

// TestBubblewrapHidesTheHomeDirectoryAndKeepsTheWorkspaceReadOnly runs a real
// sandbox. It is skipped where bubblewrap or unprivileged namespaces are absent.
func TestBubblewrapHidesTheHomeDirectoryAndKeepsTheWorkspaceReadOnly(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap not installed")
	}
	if err := exec.Command("bwrap", "--ro-bind", "/", "/", "true").Run(); err != nil {
		t.Skip("unprivileged namespaces unavailable: ", err)
	}
	// /var/tmp is not replaced by the sandbox, so a canary there proves the home
	// directory itself is hidden rather than /tmp being replaced.
	parent, err := os.MkdirTemp("/var/tmp", "diffuse-sandbox-")
	if err != nil {
		t.Skip("cannot create a canary directory: ", err)
	}
	t.Cleanup(func() { os.RemoveAll(parent) })
	realHome := filepath.Join(parent, "home")
	if err := os.MkdirAll(realHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realHome, "secret"), []byte("credentials"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", realHome)
	request, source := change()
	body := `if test -e "` + filepath.Join(realHome, "secret") + `"; then r=visible; else r=hidden; fi
if (echo x > write-test) 2>/dev/null; then w=writable; else w=readonly; fi
if (echo x > "$HOME/state") 2>/dev/null; then s=ok; else s=broken; fi
printf '{"outcome":"partial","reviewed_files":[],"reason":"secret=%s workspace=%s state=%s","findings":[]}' "$r" "$w" "$s"`
	client := script(t, body, func(c *Config) { c.Sandbox = "bwrap" })
	reason := client.Run(context.Background(), request, source, nil).Report.Reason
	if reason != "secret=hidden workspace=readonly state=ok" {
		t.Fatalf("sandbox view = %q", reason)
	}
}

func TestNewCreatesPrivateVendorStateDirectories(t *testing.T) {
	client := script(t, `true`)
	for _, name := range []string{"", ".claude", ".codex"} {
		info, err := os.Stat(filepath.Join(client.config.Home, name))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("%q: %v %v", name, info, err)
		}
	}
}

func TestDoctorReportsMissingSignInAndStartFailures(t *testing.T) {
	home := t.TempDir()
	// A fake "claude" whose --version works and whose "auth status" fails, like a fresh login.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nif [ \"$1\" = --version ]; then echo '9.9.9 (Fake)'; exit 0; fi\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	checks := Doctor(context.Background(), Config{Kind: Claude, Home: home, Sandbox: "none"})
	if len(checks) != 3 || !checks[0].OK || !checks[1].OK || checks[1].Detail != "9.9.9 (Fake)" || checks[2].OK || !strings.Contains(checks[2].Detail, "diffuse login") {
		t.Fatalf("checks = %+v", checks)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho signed in as someone\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if checks = Doctor(context.Background(), Config{Kind: Claude, Home: home, Sandbox: "none"}); !checks[len(checks)-1].OK {
		t.Fatalf("a zero exit must count as signed in: %+v", checks)
	}
	if checks = Doctor(context.Background(), Config{Kind: Claude, Executable: "diffuse-missing", Home: home, Sandbox: "none"}); len(checks) != 1 || checks[0].OK {
		t.Fatalf("a missing executable must stop at configuration: %+v", checks)
	}
	if checks = Doctor(context.Background(), Config{Kind: Command, Argv: []string{"sh"}, Home: home, Sandbox: "none"}); len(checks) != 2 || !checks[1].OK {
		t.Fatalf("command profiles: %+v", checks)
	}
}

func TestDoctorRunsTheProbeInsideTheRealSandbox(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap not installed")
	}
	if err := exec.Command("bwrap", "--ro-bind", "/", "/", "true").Run(); err != nil {
		t.Skip("unprivileged namespaces unavailable")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then test -w \"$HOME\" && echo sandboxed-ok; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	checks := Doctor(context.Background(), Config{Kind: Claude, Home: filepath.Join(t.TempDir(), "h"), Sandbox: "bwrap"})
	if len(checks) != 3 || !checks[1].OK || checks[1].Detail != "sandboxed-ok" || !checks[2].OK {
		t.Fatalf("checks = %+v", checks)
	}
}
