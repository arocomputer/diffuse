package agent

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
	request, source := change()
	client := script(t, `printf '{"outcome":"partial","reviewed_files":[],"reason":"HOME=%s ALLOWED=%s CANARY=%s","findings":[]}' "$HOME" "$DIFFUSE_TEST_ALLOWED" "$DIFFUSE_TEST_CANARY"`, func(c *Config) { c.PassEnv = []string{"DIFFUSE_TEST_ALLOWED"} })
	reason := client.Run(context.Background(), request, source, nil).Report.Reason
	if !strings.Contains(reason, "HOME="+client.config.Home) || !strings.Contains(reason, "ALLOWED=ok") || strings.Contains(reason, "leak") {
		t.Fatalf("environment leaked or was misconfigured: %q", reason)
	}
}

func TestSandboxIsRequiredUnlessDisabledExplicitly(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // No bwrap; the only reachable program is none.
	if _, err := New(Config{Kind: Claude, Executable: "/bin/sh", Home: t.TempDir()}); err == nil || !strings.Contains(err.Error(), `sandbox = "none"`) {
		t.Fatalf("error = %v", err)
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
