package term

import (
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

var (
	emphasis = lipgloss.NewStyle().Bold(true)
	muted    = lipgloss.NewStyle().Faint(true)
	success  = lipgloss.NewStyle().Foreground(lipgloss.Green)
	warning  = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	danger   = lipgloss.NewStyle().Foreground(lipgloss.Red)
	info     = lipgloss.NewStyle().Foreground(lipgloss.Blue)
)

const indent = "  "

// Use advertised colors only. A terminal background query can leave a reply
// queued for the next prompt on a slow connection.
func (t *Term) setPalette() {
	color := "4"
	t.add, t.remove = success, danger
	switch colorprofile.Env(os.Environ()) {
	case colorprofile.TrueColor:
		bg := os.Getenv("COLORFGBG")
		color = "#3466D8"
		add, addBG, remove, removeBG := "#99E4B1", "#142D23", "#FFABA9", "#361D24"
		if strings.HasSuffix(bg, ";15") || strings.HasSuffix(bg, ";7") {
			color = "#1B4BC2"
			add, addBG, remove, removeBG = "#146536", "#E2F5E8", "#982429", "#FCE7E7"
		}
		t.add = success.Foreground(lipgloss.Color(add)).Background(lipgloss.Color(addBG))
		t.remove = danger.Foreground(lipgloss.Color(remove)).Background(lipgloss.Color(removeBG))
	case colorprofile.ANSI256:
		color = "26"
	}
	t.accent = lipgloss.NewStyle().Foreground(lipgloss.Color(color))
}

func (t *Term) style(style lipgloss.Style, text string) string {
	if !t.color || text == "" {
		return text
	}
	if !strings.Contains(text, "\n") {
		return style.Render(text)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = style.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

func (t *Term) Bold(s string) string    { return t.style(emphasis, s) }
func (t *Term) Dim(s string) string     { return t.style(muted, s) }
func (t *Term) Code(s string) string    { return t.style(t.accent, s) }
func (t *Term) Danger(s string) string  { return t.style(danger, s) }
func (t *Term) Warning(s string) string { return t.style(warning, s) }
func (t *Term) Info(s string) string    { return t.style(info, s) }

// Diff keeps +/- visible even without color and uses a subtle surface on truecolor terminals.
func (t *Term) Diff(sign, code string) string {
	line := sign + " " + code
	switch sign {
	case "+":
		return t.style(t.add, line)
	case "-":
		return t.style(t.remove, line)
	default:
		return t.Dim(line)
	}
}

func (t *Term) mark(kind string) string {
	if !t.tty {
		return map[string]string{"ok": "ok", "fail": "FAIL", "warn": "warn", "ask": ">", "note": "-"}[kind]
	}
	switch kind {
	case "ok":
		return t.style(success, "✔")
	case "fail":
		return t.Danger("✖")
	case "warn":
		return t.Warning("!")
	case "note":
		return t.Code("◆")
	case "ask":
		return t.Code("❯")
	}
	return "•"
}

// Cells measures the display width of one line, including styled text.
func Cells(text string) int { return ansi.StringWidth(text) }

func truncate(s string, room int) string {
	if room < 1 {
		return ""
	}
	return ansi.Truncate(s, room, "…")
}

// Hardwrap splits a single line at grapheme boundaries, preserving spaces.
func Hardwrap(line string, limit int) []string {
	if len(line) <= limit {
		return []string{line}
	}
	return strings.Split(ansi.Hardwrap(line, limit, true), "\n")
}
