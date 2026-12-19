package watch

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestStatusSeparatesConfiguredModelsFromRunningReview(t *testing.T) {
	now := time.Now()
	d := dashboard{host: "workstation", repos: []string{"org/repo"}, running: true,
		settings: config.Settings{Provider: "gateway", Model: "default-model", ReviewModels: config.ReviewModels{
			Auto: true, Deep: "gateway/deep-model", Alternates: []string{"gateway/other-model"}, Verification: "gateway/verifier",
		}},
		activity: runner.Activity{Started: now.Add(-time.Hour), Active: &runner.ReviewEvent{Repo: "org/repo", Number: 7, Title: "Fix \x1b[2J" + strings.Repeat("界", 40), Model: "other-model", State: "Reviewing", At: now.Add(-time.Minute)}},
	}
	ui := term.With(io.Discard, true, false)
	for _, width := range []int{24, 40, 76} {
		lines := d.render(ui, width, now)
		for _, line := range lines {
			if term.Cells(line) > width || strings.Contains(line, "\x1b") {
				t.Fatalf("unsafe line at %d: %q", width, line)
			}
		}
		body := strings.Join(lines, "\n")
		if !strings.Contains(body, "Auto") || !strings.Contains(body, "Reviewing") || strings.Contains(body, "verifier") || !strings.Contains(body, "other-model") {
			t.Fatal(body)
		}
	}
	d.running = false
	d.settings.ReviewModels = config.ReviewModels{Deep: "gateway/deep-model", Alternates: []string{"other/manual-only"}}
	body := strings.Join(d.render(ui, 76, now), "\n")
	if !strings.Contains(body, "default-model") || strings.Contains(body, "manual-only") || strings.Contains(body, "deep-model") || strings.Contains(body, "#7") || strings.Contains(body, "Reviewing") {
		t.Fatal(body)
	}
}
