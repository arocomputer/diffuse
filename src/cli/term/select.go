package term

import (
	"errors"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"
)

type Choice struct {
	Label, Detail, Note string
}

var (
	ErrCancelled      = errors.New("cancelled")
	ErrNotInteractive = errors.New("not an interactive terminal")
)

// Select requires terminal input and output. On confirmation it returns the
// original choice index. Esc and Ctrl-C return ErrCancelled.
func (t *Term) Select(title string, choices []Choice, selected int, in *os.File) (int, error) {
	return t.choose(title, choices, selected, false, nil, in)
}

// Search filters labels as you type. A non-nil checked slice enables
// multi-select and is updated only on confirmation.
func (t *Term) Search(title string, choices []Choice, selected int, checked []bool, in *os.File) (int, error) {
	return t.choose(title, choices, selected, true, checked, in)
}

func (t *Term) choose(title string, choices []Choice, selected int, search bool, checked []bool, in *os.File) (int, error) {
	if !t.tty || in == nil || !term.IsTerminal(int(in.Fd())) {
		return 0, ErrNotInteractive
	}
	if selected < 0 || selected >= len(choices) || checked != nil && len(checked) != len(choices) {
		return 0, ErrCancelled
	}
	m := newMenu(t, title, choices, selected, search, checked)
	if _, err := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(t.out)).Run(); err != nil {
		return 0, err
	}
	if !m.confirmed {
		return 0, ErrCancelled
	}
	copy(checked, m.checked)
	return m.matches[m.matchCursor], nil
}

type menu struct {
	term                 *Term
	title                string
	choices              []Choice
	search               bool
	checked              []bool
	query                string
	matches              []int
	matchCursor, longest int
	width, height        int
	confirmed, cancelled bool
}

func newMenu(t *Term, title string, choices []Choice, selected int, search bool, checked []bool) *menu {
	m := &menu{term: t, title: title, choices: choices, search: search, checked: slices.Clone(checked), width: 80, height: 24}
	for _, c := range choices {
		m.longest = max(m.longest, Cells(c.Label))
	}
	m.filter("")
	m.matchCursor = selected
	return m
}

func (m *menu) filter(query string) {
	m.query, m.matchCursor = query, 0
	m.matches = m.matches[:0]
	for i, c := range m.choices {
		if query == "" || strings.Contains(strings.ToLower(c.Label), query) {
			m.matches = append(m.matches, i)
		}
	}
}

func (m *menu) Init() tea.Cmd { return nil }

func (m *menu) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.cancelled || m.confirmed {
		return m, tea.Quit
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 && msg.Height > 0 {
			m.width, m.height = msg.Width, msg.Height
		}
	case tea.PasteMsg:
		m.typeQuery(msg.Content)
	case tea.KeyPressMsg:
		key := msg.String()
		if !m.search {
			switch key {
			case "j", "J":
				key = "down"
			case "k", "K":
				key = "up"
			case "q":
				key = "esc"
			}
		}
		n := len(m.matches)
		switch key {
		case "esc":
			if m.query != "" {
				m.filter("")
				break
			}
			fallthrough
		case "ctrl+c", "ctrl+d":
			m.cancelled = true
			return m, tea.Quit
		case "down", "up":
			if n > 0 {
				step := 1
				if key == "up" {
					step = -1
				}
				m.matchCursor = (m.matchCursor + n + step) % n
			}
		case "space":
			if m.search {
				if n > 0 && m.checked != nil {
					i := m.matches[m.matchCursor]
					m.checked[i] = !m.checked[i]
				}
				break
			}
			fallthrough
		case "enter":
			if n > 0 {
				m.confirmed = true
				return m, tea.Quit
			}
		case "backspace", "ctrl+h":
			if m.query != "" {
				_, size := utf8.DecodeLastRuneInString(m.query)
				m.filter(m.query[:len(m.query)-size])
			}
		default:
			m.typeQuery(msg.Text)
		}
	}
	return m, nil
}

func (m *menu) typeQuery(text string) {
	if !m.search || text == "" {
		return
	}
	var query strings.Builder
	query.WriteString(m.query)
	for _, r := range text {
		if query.Len() >= 220 {
			break
		}
		if unicode.IsPrint(r) {
			query.WriteRune(unicode.ToLower(r))
		}
	}
	m.filter(query.String())
}
