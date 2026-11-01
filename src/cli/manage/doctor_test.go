package manage

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestDoctorSaysWhenTheManagedAgentIsNotInstalled(t *testing.T) {
	isolatedHome(t)
	saveSettings(t, config.Settings{Kind: "claude"})
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "ok reviewer  claude\n") || !strings.Contains(out, "FAIL installed  Claude Code is not installed; run 'diffuse setup'") || strings.Contains(out, "starts in the sandbox") || !strings.Contains(out, "Something needs attention") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := agents.Open(); err == nil || !strings.Contains(err.Error(), "diffuse setup") {
		t.Fatalf("a review must say how to install: %v", err)
	}
}

func TestDoctorChecksTheReviewerWithoutCallingAModel(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	if code, _, _ := invoke(t, "doctor"); code != 2 {
		t.Fatalf("no profile: exit %d, want 2", code)
	}
	invoke(t, "setup", "--reviewer", "diffuse", "--provider", "anthropic", "--model", "m")
	code, out, _ := invoke(t, "doctor")
	if code != 1 || !strings.Contains(out, "FAIL api key  ANTHROPIC_API_KEY is not set") || !strings.Contains(out, "ok reviewer  diffuse · anthropic · model m") {
		t.Fatalf("missing key: %d %s", code, out)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	code, out, _ = invoke(t, "doctor", "--format", "json")
	var report struct {
		OK     bool                    `json:"ok"`
		Checks []struct{ Name string } `json:"checks"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || !report.OK || len(report.Checks) != 4 || report.Checks[3].Name != "sandboxed bash" || strings.Contains(out, "sk-test") {
		t.Fatalf("with key: %d %s", code, out)
	}
}
