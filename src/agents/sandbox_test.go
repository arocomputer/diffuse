package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentEnvironmentIsScrubbedAndHomeIsThePrivateDirectory(t *testing.T) {
	t.Setenv("DIFFUSE_TEST_CANARY", "leak")
	t.Setenv("DIFFUSE_TEST_ALLOWED", "ok")
	request, source := agentChange()
	client := script(t, `printf '{"outcome":"partial","reviewed_files":[],"reason":"HOME=%s ALLOWED=%s CANARY=%s","findings":[]}' "$HOME" "$DIFFUSE_TEST_ALLOWED" "$DIFFUSE_TEST_CANARY"`, func(c *VendorConfig) { c.PassEnv = []string{"DIFFUSE_TEST_ALLOWED"} })
	reason := client.Run(context.Background(), request, source, nil).Report.Reason
	if !strings.Contains(reason, "HOME="+client.config.Home) || !strings.Contains(reason, "ALLOWED=ok") || strings.Contains(reason, "leak") {
		t.Fatalf("environment leaked or was misconfigured: %q", reason)
	}
}

func TestSandboxIsRequiredUnlessDisabledExplicitly(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // No bwrap; the only reachable program is none.
	if _, err := NewVendor(VendorConfig{Kind: Claude, Executable: "/bin/sh", Home: t.TempDir()}); err == nil || !strings.Contains(err.Error(), `sandbox = "none"`) {
		t.Fatalf("error = %v", err)
	}
}

// TestBubblewrapOptionalSystemMounts keeps tool and TLS symlink targets available
// read-only, without requiring either distribution's paths on the test host.
func TestBubblewrapOptionalSystemMounts(t *testing.T) {
	args := (&Vendor{}).bubblewrap("", "", "")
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
	args := (&Vendor{}).bubblewrap("", "", "")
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

// TestExtraCertificateEnvironmentRequiresPassEnv pins the configuration example:
// Node's extra certificate variable is forwarded only when explicitly requested.
func TestExtraCertificateEnvironmentRequiresPassEnv(t *testing.T) {
	t.Setenv("NODE_EXTRA_CA_CERTS", "/usr/local/share/ca-certificates/extra.pem")
	client := &Vendor{}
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

// TestBubblewrapAllowsOnlyRuntimeAndRunFiles checks the real filesystem boundary,
// including a home PATH directory and a host directory outside system mounts.
func TestBubblewrapAllowsOnlyRuntimeAndRunFiles(t *testing.T) {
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
echo state > "$HOME/state"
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
	client, err := NewVendor(VendorConfig{Kind: Claude, Executable: link, Home: agentHome, Sandbox: "bwrap",
		PassEnv: []string{"DIFFUSE_TEST_HOME_SECRET", "DIFFUSE_TEST_HOST_SECRET"}})
	if err != nil {
		t.Fatal(err)
	}
	request, source := agentChange()
	if report := client.Run(context.Background(), request, source, nil).Report; report.Reason != "allowlist-ok" {
		t.Fatalf("sandbox report = %+v", report)
	}
}

// TestAgentPathExcludesOperatorTools pins PATH even when explicitly forwarded.
func TestAgentPathExcludesOperatorTools(t *testing.T) {
	client := script(t, `printf '{"outcome":"partial","reviewed_files":[],"reason":"%s","findings":[]}' "$PATH"`,
		func(c *VendorConfig) { c.PassEnv = []string{"PATH"} })
	t.Setenv("PATH", "/operator/tools")
	request, source := agentChange()
	want := "/usr/local/bin:/usr/bin:/bin:" + filepath.Dir(client.exe)
	if report := client.Run(context.Background(), request, source, nil).Report; report.Reason != want {
		t.Fatalf("agent PATH = %q, want %q", report.Reason, want)
	}
}
