package manage

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDoctorChecksTheReviewerWithoutCallingAModel(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	if code, _, _ := invoke(t, "doctor"); code != 2 {
		t.Fatalf("no profile: exit %d, want 2", code)
	}
	invoke(t, "setup", "--provider", "anthropic", "--model", "m")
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
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || !report.OK || len(report.Checks) != 4 || report.Checks[3].Name != "review tools" || strings.Contains(out, "sk-test") {
		t.Fatalf("with key: %d %s", code, out)
	}
}
