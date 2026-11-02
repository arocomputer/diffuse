package codex

import (
	"slices"
	"testing"
)

// Codex's own sandbox cannot start inside Diffuse's, so it is skipped only there.
func TestArgumentsKeepCodexSandboxUnlessConfined(t *testing.T) {
	if got := arguments("", "w", "o", false); !slices.Contains(got, "read-only") || slices.Contains(got, "danger-full-access") {
		t.Fatalf("unconfined run must keep Codex's read-only sandbox: %v", got)
	}
	if got := arguments("", "w", "o", true); !slices.Contains(got, "danger-full-access") {
		t.Fatalf("confined run must not start a second sandbox: %v", got)
	}
}
