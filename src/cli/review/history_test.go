package review

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

func TestRecheckFollowsTheBranchAndOriginalScope(t *testing.T) {
	isolatedHome(t)
	dir := fixture(t)
	t.Chdir(dir)
	base := fixtureGit(t, dir, "rev-parse", "HEAD")
	if err := os.WriteFile("private.go", []byte("withheld\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	useAPI(t, provider(t, &calls, report.Finding{Path: "code.go", Line: 1, Title: "Missing guard", Body: "Unsafe input.", Evidence: "after"}).URL)
	if code, _, err := invoke(t, "review", "--working", "--no-local", "--base", "HEAD", "--exclude-path", "private.go"); code != 4 {
		t.Fatalf("initial review: %d %s", code, err)
	}
	fixtureGit(t, dir, "commit", "-qam", "change")
	if err := os.WriteFile("code.go", []byte("fixed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("DIFFUSE_HOME")+"/rules.md", []byte("Personal rule."), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"recheck", "--dry-run", "--format", "json"}
	code, out, err := invoke(t, args...)
	var dry struct{ Request report.Request }
	if code != 0 || json.Unmarshal([]byte(out), &dry) != nil {
		t.Fatalf("preview: %d %s %s", code, out, err)
	}
	r := dry.Request
	if r.LocalRules != "" || r.Identity.BaseSHA != base || len(r.Lines) != 2 || r.Lines[1].Text != "fixed" || strings.Join(r.Reported, ",") != "code.go:1 Missing guard" || strings.Join(r.ExcludedFiles, ",") != "private.go" {
		t.Fatalf("incorrect scope: %s", out)
	}
	if err := os.Remove("private.go"); err != nil {
		t.Fatal(err)
	}
	if code, _, err := invoke(t, args...); code != 0 {
		t.Fatalf("removed exclusion blocked recheck: %s", err)
	}
	offered := func() bool {
		ctx, cancel := context.WithCancel(t.Context())
		all, err := entries(ctx, "")
		cancel() // Keys must outlive the time allowed for listing.
		if err != nil || len(all) != 1 {
			t.Fatal(all, err)
		}
		m := newBrowser(term.With(io.Discard, true, false), all)
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		footer := strings.Contains(m.View().Content, "r recheck")
		m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
		if m.confirm != footer {
			t.Fatal("the footer and the recheck key disagree")
		}
		return m.confirm
	}
	if !offered() {
		t.Fatal("history did not offer a recheck on the reviewed branch")
	}
	fixtureGit(t, dir, "switch", "-qc", "unrelated")
	if offered() {
		t.Fatal("history offered a recheck on another branch")
	}
	if code, _, _ := invoke(t, args...); code != 2 || calls.Load() != 1 {
		t.Fatalf("reused another branch's review or made a model call: %d, %d calls", code, calls.Load())
	}
}

func TestHistoryOpensMatchingRunAndReturnsToSearch(t *testing.T) {
	isolatedHome(t)
	s, err := sessions.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const first = "1234567890abcdef"
	for i, id := range []string{first, "234567890abcdef1"} {
		now := time.Now().Add(time.Duration(i-2) * time.Minute)
		if err := s.Begin(id, "head", sessions.Scope{Thread: first, Repository: "project", Branch: "fix"}, now); err != nil {
			t.Fatal(err)
		}
		rep := report.Report{Outcome: report.Completed, Title: []string{"First change", "Later fix"}[i], Summary: []string{"Older explanation", "Latest result"}[i]}
		if err := s.Finish(id, engine.ReviewResult{Report: rep}, "", now); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(t.TempDir())
	all, err := entries(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	m := newBrowser(term.With(io.Discard, true, false), all)
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 14})
	m.filter("first")
	if len(m.matches) != 1 || len(m.threads) != 1 {
		t.Fatal("matching thread missing")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if view := m.View().Content; !strings.Contains(view, "Older explanation") || strings.Contains(view, first) || m.action != "" {
		t.Fatal(view)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if view := m.View().Content; !strings.Contains(view, "Latest result") {
		t.Fatal(view)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if view := m.View().Content; !strings.Contains(view, "/ first") || m.reading {
		t.Fatal(view)
	}
}

func TestHistoryKeepsOutcomeAndAgeAlignedAcrossRuns(t *testing.T) {
	now := time.Now()
	local := entry{thread: "local", Title: "Handle 東京 retries", Repo: "project", Branch: "feature/東京-retry-policy", Status: "1 issue", Updated: now.Add(-29 * time.Minute)}
	prior := local
	prior.Status = "12 issues"
	pr := entry{URL: "https://github.com/org/project/pull/42", Title: "Refresh cache", Status: "Clean", Updated: now.Add(-2 * time.Hour)}
	for _, width := range []int{37, 80} {
		m := newBrowser(term.With(io.Discard, true, width == 80), []entry{local, prior, pr})
		m.Update(tea.WindowSizeMsg{Width: width, Height: 8})
		for _, status := range []string{local.Status, prior.Status} {
			view := ansi.Strip(m.View().Content)
			rows := strings.Split(view, "\n")
			column := func(row, label string) int {
				before, _, found := strings.Cut(row, label)
				if !found || term.Cells(row) >= width {
					t.Fatalf("missing %q or wrapped row:\n%s", label, view)
				}
				return term.Cells(before)
			}
			if column(rows[2], status) != column(rows[3], "Clean") || column(rows[2], "29m") != column(rows[3], "2h") {
				t.Fatal(view)
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
		}
	}
}

func TestPublishedHistoryIsReadableAndViewOnly(t *testing.T) {
	item := entry{URL: "https://github.com/org/project/pull/42", Title: "Review retries", Updated: time.Now(),
		remote: "| **P1** | Missing guard | [`client.go:7`](https://github.com/org/project/blob/abc/client.go#L7) |\n\n\x1b[2J\n<sub>Review 1 · `aaaaaaaa`</sub>"}
	m := newBrowser(term.With(io.Discard, true, false), []entry{item})
	m.Update(tea.WindowSizeMsg{Width: 38, Height: 16})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	view := m.View().Content
	if !strings.Contains(view, "org/project #42") || !strings.Contains(view, "client.go:7") || strings.Contains(view, "/blob/") || strings.Contains(view, "aaaaaaaa") || strings.Contains(view, "\x1b") {
		t.Fatal(view)
	}
	for _, key := range "rf" {
		m.Update(tea.KeyPressMsg{Code: key, Text: string(key)})
	}
	if m.action != "" || m.confirm {
		t.Fatal("published text offered a local review action")
	}
}
