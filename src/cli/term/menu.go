package term

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// View leaves only confirmed choices in scrollback.
func (m *menu) View() tea.View {
	t := m.term
	if m.cancelled {
		return tea.NewView("")
	}
	if m.confirmed {
		result := m.choices[m.matches[m.matchCursor]].Label
		if m.checked != nil {
			result = "confirmed"
		}
		line := indent + t.mark("ok") + " " + m.title + "  " + t.Dim(result)
		return tea.NewView(truncate(line, m.width-1) + "\n")
	}
	n := len(m.matches)
	page := min(n, max(1, m.height-5), 12)
	start := min(max(0, m.matchCursor-page/2), n-page)
	position := ""
	if n > page {
		position = fmt.Sprintf("  %d/%d", m.matchCursor+1, n)
	}
	title := t.Bold(truncate(m.title, m.width-3-len(position))) + t.Dim(position)
	var filter, detail string
	if m.search {
		query := m.query
		if extra := Cells(query) - (m.width - 10); extra > 0 {
			query = ansi.TruncateLeft(query, extra+1, "")
		}
		filter = indent + t.Dim("Find  ") + query + t.Code("▏")
		detail = "No matches"
		if n > 0 {
			detail = m.choices[m.matches[m.matchCursor]].Detail
		}
	}
	lines := []string{indent + title, filter}
	for j, i := range m.matches[start : start+page] {
		lines = append(lines, m.row(i, start+j == m.matchCursor))
	}
	lines = append(lines, indent+t.Dim(detail), indent+t.Dim(m.hint()))
	for i, s := range lines {
		lines[i] = truncate(s, m.width-1)
	}
	return tea.NewView(strings.Join(lines, "\n"))
}

func (m *menu) row(i int, active bool) string {
	t, c := m.term, m.choices[i]
	label := c.Label
	if m.checked != nil {
		if m.checked[i] {
			label = "[x] " + label
		} else {
			label = "[ ] " + label
		}
	}
	pointer := " "
	if active {
		pointer, label = t.mark("ask"), t.Code(label)
	}
	line := indent + pointer + " " + label
	space := m.width - 7 - m.longest
	if m.search {
		if c.Note != "" && Cells(line)+Cells(c.Note)+3 <= m.width {
			return line + "  " + t.Dim(c.Note)
		}
		return line
	}
	if space < 4 || (c.Detail == "" && c.Note == "") {
		return line
	}
	line += strings.Repeat(" ", m.longest-Cells(c.Label)+2)
	note := truncate(c.Note, space)
	if note != "" {
		space -= Cells(note) + 2
	}
	if c.Detail != "" && space >= 4 {
		line += t.Dim(truncate(c.Detail, space))
		if note != "" {
			line += "  "
		}
	}
	return line + t.style(success, note)
}

func (m *menu) hint() string {
	if m.checked != nil {
		if m.width < 40 {
			return "Space  ↵  Esc"
		}
		return "Space toggle   ↵ save   Esc back"
	}
	if m.width < 40 {
		return "↑↓  ↵  Esc"
	}
	return "↑↓ move   ↵ choose   Esc back"
}
