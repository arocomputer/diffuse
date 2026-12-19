package manage

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/store/config"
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
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || !report.OK || strings.Contains(out, "sk-test") {
		t.Fatalf("with key: %d %s", code, out)
	}
	names := map[string]bool{}
	for _, c := range report.Checks {
		names[c.Name] = true
	}
	for _, name := range []string{"review tools", "git", "bun", "storage"} {
		if !names[name] {
			t.Errorf("missing check %q", name)
		}
	}
}

func TestDoctorChecksAlternateCredentialsWithoutChangingProvider(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "synthetic")
	path, _ := config.Path()
	s := config.Settings{Provider: "openai", Model: "default", ReviewModels: config.ReviewModels{Deep: "anthropic/other", Verification: "anthropic/other"}}
	if err := config.Save(path, s); err != nil {
		t.Fatal(err)
	}
	code, out, _ := invoke(t, "doctor")
	if code != 1 || strings.Count(out, "anthropic/other") != 1 || !strings.Contains(out, "ANTHROPIC_API_KEY") || strings.Contains(out, "synthetic") {
		t.Fatal(code, out)
	}
	if code, out, _ := invoke(t, "doctor", "openai"); code != 0 || strings.Contains(out, "anthropic") {
		t.Fatal(code, out)
	}
}

func TestDoctorExplainsInvalidSettingsWithoutEchoingValues(t *testing.T) {
	isolatedHome(t)
	path, _ := config.Path()
	if err := os.WriteFile(path, []byte(`{"model":"openai/m","review":{"unknown":"sensitive-value"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := invoke(t, "doctor", "--format", "json")
	if code != 2 || !json.Valid([]byte(out)) || !strings.Contains(out, "/review/unknown") || strings.Contains(out+diag, "sensitive-value") {
		t.Fatal(code, out, diag)
	}
}
