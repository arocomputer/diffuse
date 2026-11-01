package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorReportsMissingSignInAndStartFailures(t *testing.T) {
	home := t.TempDir()
	// A fake "claude" whose --version works and whose "auth status" fails, like a fresh login.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nif [ \"$1\" = --version ]; then echo '9.9.9 (Fake)'; exit 0; fi\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	checks := Doctor(context.Background(), VendorConfig{Kind: Claude, Home: home, Sandbox: "none"})
	if len(checks) != 3 || !checks[0].OK || !checks[1].OK || checks[1].Detail != "9.9.9 (Fake)" || checks[2].OK || !strings.Contains(checks[2].Detail, "diffuse setup") {
		t.Fatalf("checks = %+v", checks)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho signed in as someone\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if checks = Doctor(context.Background(), VendorConfig{Kind: Claude, Home: home, Sandbox: "none"}); !checks[len(checks)-1].OK {
		t.Fatalf("a zero exit must count as signed in: %+v", checks)
	}
	if checks = Doctor(context.Background(), VendorConfig{Kind: Claude, Executable: "diffuse-missing", Home: home, Sandbox: "none"}); len(checks) != 1 || checks[0].OK {
		t.Fatalf("a missing executable must stop at configuration: %+v", checks)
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
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then test -w \"$HOME/.claude\" && ! test -w \"$HOME\" && echo sandboxed-ok; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	checks := Doctor(context.Background(), VendorConfig{Kind: Claude, Home: filepath.Join(t.TempDir(), "h"), Sandbox: "bwrap"})
	if len(checks) != 3 || !checks[1].OK || checks[1].Detail != "sandboxed-ok" || !checks[2].OK {
		t.Fatalf("checks = %+v", checks)
	}
}
