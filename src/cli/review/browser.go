package review

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

// browser keeps the selected thread and filter when returning from a report.
type browser struct {
	t                                      *term.Term
	threads                                [][]entry
	matches                                []int
	versions                               []int
	tab, statusWidth                       int
	cursor, version, offset, width, height int
	searching, reading, confirm            bool
	query, action, notice                  string
	report                                 []string
}

func newBrowser(t *term.Term, all []entry) *browser {
	m := &browser{t: t, width: 80, height: 24}
	type key struct {
		store sessions.Store
		id    string
	}
	groups := map[key]int{}
	for _, e := range all {
		m.statusWidth = max(m.statusWidth, term.Cells(term.Text(e.Status)))
		e.search = strings.ToLower(strings.Join([]string{e.Title, e.source(), e.Branch, e.Model, e.search, e.URL, e.remote}, " "))
		k := key{e.store, e.thread}
		if e.URL != "" {
			k = key{id: strings.ToLower(e.URL)}
		}
		i, ok := groups[k]
		if !ok {
			i = len(m.threads)
			groups[k] = i
			m.threads = append(m.threads, nil)
		}
		m.threads[i] = append(m.threads[i], e)
	}
	m.filter("")
	return m
}

func (m *browser) filter(query string) {
	m.query, m.cursor, m.version = query, 0, 0
	query = strings.ToLower(query)
	m.matches = m.matches[:0]
	m.versions = m.versions[:0]
	for i, runs := range m.threads {
		if m.tab == 1 && runs[0].URL != "" || m.tab == 2 && runs[0].URL == "" {
			continue
		}
		for version, e := range runs {
			if query == "" || strings.Contains(e.search, query) {
				m.matches = append(m.matches, i)
				m.versions = append(m.versions, version)
				break
			}
		}
	}
	if len(m.versions) > 0 {
		m.version = m.versions[0]
	}
}

func (m *browser) selected() entry { return m.threads[m.matches[m.cursor]][m.version] }
func (m *browser) Init() tea.Cmd   { return nil }

func (m *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(10, msg.Width), max(4, msg.Height)
		if m.reading {
			m.load()
		}
	case tea.PasteMsg:
		if m.searching {
			m.input(msg.Content)
		}
	case tea.KeyPressMsg:
		key := msg.String()
		m.notice = ""
		if key == "ctrl+c" || key == "ctrl+d" {
			return m, tea.Quit
		}
		if m.confirm {
			m.confirm = false
			if key == "enter" {
				m.action = "recheck"
				return m, tea.Quit
			}
			return m, nil
		}
		if key == "tab" && !m.reading {
			m.tab = (m.tab + 1) % 3
			m.filter(m.query)
			return m, nil
		}
		if m.searching {
			switch key {
			case "esc":
				m.searching = false
				m.filter("")
			case "enter", "down", "up":
				m.searching = false
				if key != "enter" {
					m.move(key)
				} else if len(m.matches) > 0 {
					m.reading = true
					m.load()
				}
			case "backspace", "ctrl+h":
				_, n := utf8.DecodeLastRuneInString(m.query)
				m.filter(m.query[:len(m.query)-n])
			case "space":
				m.input(" ")
			default:
				m.input(msg.Text)
			}
			return m, nil
		}
		switch key {
		case "q":
			return m, tea.Quit
		case "esc":
			if m.reading {
				m.reading = false
				m.offset = 0
				m.report = nil
			} else if m.query != "" {
				m.filter("")
			} else {
				return m, tea.Quit
			}
		case "/":
			if !m.reading {
				m.searching = true
			}
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
			m.move(key)
		default:
			if len(m.matches) == 0 {
				return m, nil
			}
			e := m.selected()
			switch key {
			case "enter":
				if !m.reading {
					m.reading = true
					m.load()
				}
			case "left", "right":
				delta := 1
				if key == "right" {
					delta = -1
				}
				m.version = max(0, min(m.version+delta, len(m.threads[m.matches[m.cursor]])-1))
				m.offset = 0
				if m.reading {
					m.load()
				}
			case "o":
				if e.URL != "" {
					if !m.reading {
						m.reading = true
						m.load()
					}
					if err := openPull(e.URL); err != nil {
						m.offset = 0
						m.notice = err.Error()
					}
				}
			case "r":
				if e.recheck() {
					m.confirm = true
				}
			case "f":
				if e.feedback() {
					m.action = "feedback"
					return m, tea.Quit
				}
			}
		}
	}
	return m, nil
}

func (m *browser) input(s string) {
	q := m.query
	for _, r := range s {
		if len(q) >= 150 {
			break
		}
		if unicode.IsPrint(r) {
			q += string(r)
		}
	}
	m.filter(q)
}

func (m *browser) move(key string) {
	step := 1
	if key == "pgup" || key == "pgdown" {
		step = m.page()
	}
	if key == "up" || key == "k" || key == "pgup" {
		step = -step
	}
	if key == "home" {
		step = -1 << 30
	}
	if key == "end" {
		step = 1 << 30
	}
	if m.reading {
		m.offset = max(0, min(m.offset+step, len(m.report)-m.page()))
	} else {
		m.cursor = max(0, min(len(m.matches)-1, m.cursor+step))
		if len(m.versions) > 0 {
			m.version = m.versions[m.cursor]
		}
	}
}

func (m *browser) page() int {
	if m.reading {
		return max(1, m.height-4)
	}
	return max(1, min(12, m.height-6))
}

func (m *browser) load() {
	e := m.selected()
	width := renderWidth(m.width - 1)
	var text strings.Builder
	if e.remote != "" {
		text.WriteString(m.t.Bold(wrap(e.Title, width, "  ")) + "\n")
		writeLink(&text, m.t, width, e.URL)
		text.WriteByte('\n')
		text.WriteString(wrap(publishedText(e.remote), width, "  "))
	} else if r, err := e.store.Get(e.ID); err != nil || !r.UpdatedAt.Equal(e.Updated) {
		text.WriteString("  Review changed. Reopen diffuse history")
	} else if r.Result == nil {
		text.WriteString("  Review " + term.Text(string(r.Effective())))
	} else {
		view := savedView(r, false)
		view.ID = ""
		renderReview(&text, m.t, width, view, *r.Result)
	}
	m.report = strings.Split(strings.Trim(text.String(), "\n"), "\n")
	m.offset = max(0, min(m.offset, len(m.report)-m.page()))
}

// publishedText flattens Diffuse's summary tables for narrow terminals.
func publishedText(body string) string {
	clean := strings.NewReplacer("<summary>", "", "</summary>", "", "**", "", "\\|", "|", "`", "")
	var lines []string
	for line := range strings.SplitSeq(body, "\n") {
		switch line {
		case "<details>", "</details>", "> [!WARNING]", "> [!CAUTION]", "| Priority | Finding | Location |", "| File | Issues |":
			continue
		}
		if strings.HasPrefix(line, "<sub>Review ") || strings.HasPrefix(line, "| --- ") {
			continue
		}
		line = strings.TrimPrefix(line, "### ")
		line = strings.TrimPrefix(line, "> ")
		if len(line) >= 4 && strings.HasPrefix(line, "| ") && strings.HasSuffix(line, " |") {
			cells := strings.Split(line[2:len(line)-2], " | ")
			for i, cell := range cells {
				if label, _, ok := strings.Cut(cell, "]("); ok && strings.HasPrefix(label, "[") {
					cells[i] = label[1:]
				}
			}
			line = strings.Join(cells, " · ")
		}
		lines = append(lines, clean.Replace(line))
	}
	return strings.Join(lines, "\n")
}

func (m *browser) View() tea.View {
	width := min(88, m.width-1)
	var lines []string
	if m.reading {
		e := m.selected()
		when := term.Age(time.Since(e.Updated)) + " ago"
		if n := len(m.threads[m.matches[m.cursor]]); n > 1 {
			when = fmt.Sprintf("Run %d of %d  ·  %s", n-m.version, n, when)
		}
		lines = []string{historyRow(width, "  "+m.t.Bold(term.Text(e.source())), m.t.Dim(when)), ""}
		lines = append(lines, m.report[m.offset:min(m.offset+m.page(), len(m.report))]...)
	} else {
		lines = m.list(width)
	}
	if len(lines) < m.height-1 {
		lines = append(lines, "")
	}
	lines = append(lines[:min(len(lines), m.height-1)], "  "+m.t.Dim(m.hint(width-2)))
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "…")
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}

func historyRow(width int, left, right string) string {
	room := width - term.Cells(right)
	if right == "" || room < 16 {
		return left
	}
	left = ansi.Truncate(left, room-2, "…")
	return left + strings.Repeat(" ", room-term.Cells(left)) + right
}

func (m *browser) list(width int) []string {
	t := m.t
	filters := []string{"All", "Local", "GitHub"}
	for i, name := range filters {
		if i != m.tab {
			filters[i] = t.Dim(name)
		} else if t.Colored() {
			filters[i] = t.Code(name)
		} else {
			filters[i] = "[" + name + "]"
		}
	}
	tabs := strings.Join(filters, "  ")
	if width < 39 {
		tabs = filters[m.tab]
	}
	title := "  " + t.Bold("Diffuse History")
	if m.searching || m.query != "" {
		q := term.Text(m.query)
		title = "  " + t.Code("/ ") + ansi.TruncateLeft(q, max(0, term.Cells(q)-width+term.Cells(tabs)+7), "")
		if m.searching {
			title += t.Code("▏")
		}
	}
	lines := []string{historyRow(width, title, tabs), ""}
	if m.height <= 5 {
		lines = lines[:1]
	}
	if len(m.matches) == 0 {
		if m.tab == 2 && m.query == "" {
			return append(lines, "  No saved PR reviews", "  "+t.Code("diffuse history --github OWNER/REPO"))
		}
		return append(lines, "  "+t.Dim("No matching reviews"))
	}
	ageWidth := 7
	if width < 48 {
		ageWidth = 4
	}
	statusWidth := min(m.statusWidth, max(1, width-ageWidth-12))
	titleWidth := max(1, width-statusWidth-ageWidth-4)
	now := time.Now()
	start := max(0, min(m.cursor-m.page()/2, len(m.matches)-m.page()))
	for i := start; i < min(len(m.matches), start+m.page()); i++ {
		e := m.threads[m.matches[i]][m.versions[i]]
		prefix := "    "
		if i == m.cursor {
			e = m.selected()
			prefix = "  " + t.Code("❯") + " "
		}
		name := term.Text(e.Title)
		if i == m.cursor {
			name = t.Bold(name)
		}
		if _, number := e.pull(); number != "" {
			prefix += t.Dim("#" + number + " ")
		}
		age := term.Age(now.Sub(e.Updated))
		if term.Cells(age) > ageWidth {
			age, _, _ = strings.Cut(age, " ")
		}
		lines = append(lines, historyColumn(prefix+name, titleWidth)+historyColumn(m.outcome(e.Status), statusWidth)+t.Dim(age))
	}
	return append(lines, "", "    "+t.Dim(m.details(width)))
}

func historyColumn(value string, width int) string {
	value = ansi.Truncate(value, width, "…")
	return value + strings.Repeat(" ", max(2, width-term.Cells(value)+2))
}

func (m *browser) details(width int) string {
	e := m.selected()
	source := term.Text(e.source())
	suffix := ""
	if n := len(m.threads[m.matches[m.cursor]]); n > 1 {
		suffix = fmt.Sprintf(" · Run %d of %d", n-m.version, n)
		if term.Cells(source+suffix)+4 > width {
			suffix = fmt.Sprintf(" · %d/%d", n-m.version, n)
		}
	}
	room := width - 4 - term.Cells(suffix)
	if room < 4 {
		return source
	}
	if model := term.Text(e.Model); model != "" && term.Cells(source+model)+3 <= room {
		return source + suffix + " · " + model
	}
	return ansi.Truncate(source, room, "…") + suffix
}

func (m *browser) outcome(state string) string {
	switch state {
	case "failed", "cancelled", "interrupted":
		return m.t.Danger(state)
	case "partial":
		return m.t.Warning(state)
	}
	return m.t.Dim(term.Text(state))
}

func (m *browser) hint(width int) string {
	switch {
	case m.confirm:
		if width < 33 {
			return "↵ recheck  Esc cancel"
		}
		return "↵ recheck with model   Esc cancel"
	case m.notice != "":
		return term.Text(m.notice)
	case m.searching:
		if len(m.matches) == 0 {
			return "⇥ filter   Esc clear"
		}
		return "↵ open   Esc clear"
	}
	var keys []string
	if m.reading {
		e := m.selected()
		keys = []string{"Esc back"}
		if len(m.threads[m.matches[m.cursor]]) > 1 {
			keys = append(keys, "← → runs")
		}
		if e.URL != "" {
			keys = append(keys, "o GitHub")
		}
		if e.recheck() {
			keys = append(keys, "r recheck")
		}
		if e.feedback() {
			keys = append(keys, "f feedback")
		}
	} else {
		if len(m.matches) == 0 {
			return "⇥ filter   q close"
		}
		for _, hint := range []string{"↵ open   / search   ⇥ filter   q close", "↵ open  / find  ⇥ filter  q close", "↵ open  / find  ⇥  q close"} {
			if term.Cells(hint) <= width {
				return hint
			}
		}
		return "↵  /  ⇥  q close"
	}
	keys = append(keys, "q close")
	for len(keys) > 1 && term.Cells(strings.Join(keys, "   ")) > width {
		keys = keys[:len(keys)-1]
	}
	return strings.Join(keys, "   ")
}
