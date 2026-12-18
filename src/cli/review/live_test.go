package review

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
)

func TestLiveReviewReplacesUpdatesAndKeepsRecentInspections(t *testing.T) {
	live := liveReview{term: term.With(io.Discard, true, true)}
	live.update(harness.Activity{Message: "Earlier update"})
	live.update(harness.Activity{Tool: "diff", Path: "old.go"})
	live.update(harness.Activity{Tool: "search", Files: 2})
	live.update(harness.Activity{Message: "Checking callers."})
	live.update(harness.Activity{Tool: "read", Path: "client.go", Start: 4, End: 10})
	live.update(harness.Activity{Tool: "diff", Path: "retry.go"})
	view := ansi.Strip(live.render("◐", 24*time.Second, 40, 20))
	want := `  ◐  Analyzing changes               24s
  │  Checking callers.
  │
  ├  Search   2 matching files
  ├  Read     client.go:4–10
  ╰  Diff     retry.go`
	if view != want {
		t.Fatalf("unexpected live view:\n%s", view)
	}
}

func TestLiveReviewBoundsUntrustedOutput(t *testing.T) {
	live := liveReview{term: term.With(io.Discard, true, false)}
	live.update(harness.Activity{Message: "\x1b[2J\n" + strings.Repeat("界", 100)})
	live.update(harness.Activity{Tool: "read", Path: "\x1b]52;bad\a\nfile"})
	for _, width := range []int{15, 24, 41, 80} {
		view := live.render("◐", time.Minute, width, 5)
		lines := strings.Split(view, "\n")
		if strings.ContainsAny(view, "\x1b\a") || len(lines) > 5 || !strings.HasSuffix(lines[0], "1m 00s") {
			t.Fatalf("unsafe or displaced activity: %q", view)
		}
		for _, line := range lines {
			if term.Cells(line) > width {
				t.Fatalf("wrapped at %d cells: %q", width, line)
			}
		}
	}
}
