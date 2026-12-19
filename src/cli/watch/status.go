package watch

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/service"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store/config"
)

type dashboard struct {
	host             string
	running, enabled bool
	repos            []string
	settings         config.Settings
	activity         runner.Activity
}

func status(base, dir string, out io.Writer, watch bool) error {
	t := term.New(out)
	watch = watch && t.Animated()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var previous string
	rows := 0
	if watch {
		defer t.HideCursor()()
		defer func() {
			if rows > 0 {
				fmt.Fprint(out, ansi.CursorDown(rows))
			}
			fmt.Fprint(out, "\r\n")
		}()
	}
	for {
		var d dashboard
		var err error
		d.host, _ = os.Hostname()
		d.settings, err = config.Current()
		if err != nil {
			d.settings = config.Settings{}
		}
		if d.repos, err = runner.Repositories(dir); err != nil {
			return err
		}
		if d.running, err = service.Running(base); err != nil {
			return err
		}
		if d.enabled, err = service.Enabled(base); err != nil {
			return err
		}
		if d.activity, err = runner.ReadActivity(dir); err != nil {
			return err
		}
		width, height := t.Size()
		if width == 0 {
			width = 76
		}
		lines := d.render(t, min(76, max(12, width-1)), time.Now())
		if watch && height > 0 && len(lines) >= height {
			lines = lines[:max(1, height-1)]
			if height > 3 {
				lines[len(lines)-1] = t.Dim("  …")
			}
		}
		frame := strings.Join(lines, "\n")
		if frame != previous {
			output := frame + "\n"
			if watch {
				rows = len(lines) - 1
				output = "\r" + ansi.EraseScreenBelow + frame + "\r"
				if rows > 0 {
					output += ansi.CursorUp(rows)
				}
			}
			if _, err := fmt.Fprint(out, output); err != nil {
				return err
			}
			previous = frame
		}
		if !watch {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

// models lists the choices eligible for unattended jobs. An inferred author
// hint can change models only within the selected provider.
func (d dashboard) models(label func(string, string)) {
	s, m := d.settings, d.settings.ReviewModels
	if s.Model == "" {
		label("├─ Reviewer", "Unconfigured")
		return
	}
	providers := map[string]bool{s.Provider: true}
	if m.Auto {
		for _, id := range []string{m.Medium, m.Deep} {
			if provider, _, ok := strings.Cut(id, "/"); ok {
				providers[provider] = true
			}
		}
	}
	var alternates []string
	for _, id := range m.Alternates {
		provider, _, _ := strings.Cut(id, "/")
		if providers[provider] {
			alternates = append(alternates, strings.TrimPrefix(id, s.Provider+"/"))
		}
	}
	if !m.Auto && len(alternates) == 0 {
		label("├─ Reviewer", s.Model)
		return
	}
	label("├─ Reviewer", "Auto")
	label("│  Default", s.Model)
	if m.Auto && m.Medium != "" {
		label("│  Medium", strings.TrimPrefix(m.Medium, s.Provider+"/"))
	}
	if m.Auto && m.Deep != "" {
		label("│  Deep", strings.TrimPrefix(m.Deep, s.Provider+"/"))
	}
	for _, model := range alternates {
		label("│  Alternate", model)
	}
}

func (d dashboard) render(t *term.Term, width int, now time.Time) []string {
	var lines []string
	row := func(left, right string) {
		room := width - 2
		if right != "" && term.Cells(right)+12 > room {
			lines = append(lines, "  "+ansi.Truncate(left, room, "…"), "    "+ansi.Truncate(right, room-2, "…"))
			return
		}
		if right != "" {
			left = ansi.Truncate(left, room-term.Cells(right)-2, "…")
			left += strings.Repeat(" ", room-term.Cells(left)-term.Cells(right)) + right
		}
		lines = append(lines, "  "+ansi.Truncate(left, room, "…"))
	}
	row(t.Bold("Diffuse"), t.Dim(term.Text(d.host)))
	row(t.Dim(strings.Repeat("─", width-2)), "")
	a := d.activity
	state := t.Dim("Stopped")
	switch {
	case d.running && a.Resume.After(now):
		state = t.Warning("Paused · " + term.Age(a.Resume.Sub(now)))
	case d.running && a.Unhealthy(now):
		state = t.Warning("Needs attention")
	case d.running:
		state = t.Code("Running")
		if !a.Started.IsZero() {
			state += "  " + term.Age(now.Sub(a.Started))
		}
	case d.enabled:
		state = t.Danger("Service unavailable")
	}
	row(t.Bold("Automatic reviews"), state)
	label := func(name, detail string) { row(t.Dim(fmt.Sprintf("%-12s", name))+"  "+term.Text(detail), "") }
	d.models(label)
	manager := "Off"
	if d.enabled {
		manager = "systemd"
		if runtime.GOOS == "darwin" {
			manager = "launchd"
		}
	} else if d.running {
		manager = "Foreground"
	}
	label("╰─ Service", manager)
	lines = append(lines, "")
	row(t.Bold("Repositories"), fmt.Sprint(len(d.repos)))
	if len(d.repos) == 0 {
		row(t.Code("diffuse setup"), "")
	}
	for _, name := range d.repos {
		status := t.Dim("Stopped")
		active := d.running && a.Active != nil && a.Active.Repo == name
		if d.running {
			status = "Watching"
			switch {
			case active:
				status = t.Code(term.Text(a.Active.State))
			case a.Problems[name] != "":
				status = t.Warning(term.Text(a.Problems[name]))
			case a.Unhealthy(now) && len(a.Problems) == 0:
				status = t.Warning("Check logs")
			}
		}
		row(term.Text(name), status)
		if active {
			e := a.Active
			row(t.Dim("╰─ ")+fmt.Sprintf("#%d  %s", e.Number, term.Text(e.Title)), term.Age(now.Sub(e.At)))
			if e.Model != "" {
				row("   "+t.Code(term.Text(e.Model)), "")
			}
		}
	}
	if d.running && a.Unhealthy(now) || !d.running && d.enabled || d.settings.Model == "" && len(d.repos) > 0 {
		row(t.Code("diffuse doctor"), "")
	}
	if len(a.Recent) == 0 {
		return lines
	}
	lines = append(lines, "")
	row(t.Bold("Recent activity"), "")
	hour := now.Unix() / 3600
	total, peak := 0, 0
	for h := hour - 23; h <= hour; h++ {
		total += a.Hours[h]
		peak = max(peak, a.Hours[h])
	}
	if peak > 0 && width >= 48 {
		var graph strings.Builder
		for h := hour - 23; h <= hour; h++ {
			n := a.Hours[h]
			if n <= 0 {
				graph.WriteRune('·')
			} else {
				graph.WriteRune('▁' + rune(7*(n-1)/max(1, peak-1)))
			}
		}
		row(t.Code(graph.String()), t.Dim(fmt.Sprintf("%d in 24h", total)))
	}
	for _, e := range a.Recent[:min(3, len(a.Recent))] {
		outcome := term.Text(e.State)
		if e.State == "failed" || e.State == "cancelled" {
			outcome = t.Danger(outcome)
		}
		if e.State == "partial" {
			outcome = t.Warning(outcome)
		}
		if e.State == "completed" {
			outcome = "Clean"
			if e.Issues == 1 {
				outcome = "1 issue"
			} else if e.Issues > 1 {
				outcome = fmt.Sprintf("%d issues", e.Issues)
			}
		}
		title := fmt.Sprintf("#%d  %s", e.Number, term.Text(e.Title))
		if len(d.repos) != 1 || d.repos[0] != e.Repo {
			title = term.Text(e.Repo) + title
		}
		detail := outcome + "  " + t.Dim(term.Age(now.Sub(e.At)))
		if e.Model != "" && width >= term.Cells(detail)+term.Cells(term.Text(e.Model))+25 {
			detail = t.Code(term.Text(e.Model)) + "  " + detail
		}
		row(title, detail)
	}
	return lines
}
