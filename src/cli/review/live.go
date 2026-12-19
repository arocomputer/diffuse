package review

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness"
)

// runReview keeps ephemeral assistant text out of redirected and machine output.
func runReview(ctx context.Context, t *term.Term, prepared *engine.Prepared, client, verifier *harness.Client) engine.ReviewResult {
	if !t.Animated() {
		return prepared.ReviewWithVerifier(ctx, client, verifier)
	}
	live := liveReview{term: t}
	defer t.Progress(live.render)()
	return prepared.ReviewWithVerifier(ctx, client.WithActivity(live.update), verifier.WithActivity(live.update))
}

// liveReview shares only the latest paragraph and three actions with the animation.
type liveReview struct {
	term    *term.Term
	mu      sync.Mutex
	message string
	recent  []harness.Activity
}

func (l *liveReview) update(a harness.Activity) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case a.Verifying:
		l.message = "Verifying findings"
		l.recent = nil
	case a.Message != "":
		l.message = strings.Join(strings.Fields(a.Message), " ")
	case a.Tool != "":
		if a.Tool == "read" && a.Path == "" {
			return
		}
		if n := len(l.recent); n > 0 && l.recent[n-1] == a {
			return
		}
		if len(l.recent) == 3 {
			l.recent = l.recent[1:]
		}
		l.recent = append(l.recent, a)
	}
}

// render keeps the title and elapsed time above a bounded, read-only activity tree.
func (l *liveReview) render(spin string, age time.Duration, width, height int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.term
	width = min(width, 68)
	timer := elapsed(age.Milliseconds())
	title := ansi.Truncate("Analyzing changes", width-7-len(timer), "…")
	header := "  " + spin + "  " + t.Bold(title)
	header += strings.Repeat(" ", width-term.Cells(header)-len(timer)) + t.Dim(timer)
	lines := []string{header}
	if height < 2 || width < 24 {
		return header
	}
	branch := "  " + t.Dim("│")
	if l.message != "" {
		body := strings.Split(wrap(l.message, width-5, ""), "\n")
		n := min(3, height-1, len(body))
		if len(body) > n {
			body[n-1] = ansi.Truncate(body[n-1], width-6, "") + "…"
		}
		for _, line := range body[:n] {
			lines = append(lines, branch+"  "+line)
		}
	}
	count := min(len(l.recent), height-len(lines))
	if count > 0 && len(lines)+count < height {
		lines = append(lines, branch)
	}
	for i, a := range l.recent[len(l.recent)-count:] {
		name, detail := describe(a)
		label := fmt.Sprintf("%-9s", name)
		detail = ansi.Truncate(detail, width-5-len(label), "…")
		if i == count-1 {
			lines = append(lines, "  "+t.Dim("╰")+"  "+t.Code(label)+detail)
		} else {
			lines = append(lines, "  "+t.Dim("├  "+label+detail))
		}
	}
	return strings.Join(lines, "\n")
}

func describe(a harness.Activity) (string, string) {
	path := term.Text(a.Path)
	switch a.Tool {
	case "read":
		if a.Start > 0 {
			path += fmt.Sprintf(":%d", a.Start)
			if a.End > a.Start {
				path += fmt.Sprintf("–%d", a.End)
			}
		}
		return "Read", path
	case "diff":
		if path == "" {
			path = plural(a.Files, "file")
		}
		return "Diff", path
	case "search":
		return "Search", plural(a.Files, "matching file")
	case "browser":
		return "Browser", "Test site"
	}
	return "", ""
}
