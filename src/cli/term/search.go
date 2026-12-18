package term

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

// Search filters choices as you type. A non-nil checked slice enables multi-select.
// Changes are applied to checked only when the user confirms.
func (t *Term) Search(title string, choices []Choice, selected int, checked []bool, in *os.File) (int, error) {
	if !t.tty || in == nil || !term.IsTerminal(int(in.Fd())) {
		return 0, ErrNotInteractive
	}
	if selected < 0 || selected >= len(choices) || checked != nil && len(checked) != len(choices) {
		return 0, ErrCancelled
	}
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return 0, ErrNotInteractive
	}
	defer term.Restore(fd, state)
	width, height, err := term.GetSize(fd)
	if err != nil || width < 20 || height < 8 {
		width, height = 80, 24
	}
	return t.searchLoop(title, choices, selected, checked, width, height, readKeys(in, true))
}

func (t *Term) searchLoop(title string, choices []Choice, selected int, checked []bool, width, height int, next func() ([]key, error)) (int, error) {
	marks := append([]bool(nil), checked...)
	query := ""
	matches := make([]int, 0, len(choices))
	filter := func() {
		matches = matches[:0]
		for i, c := range choices {
			if strings.Contains(strings.ToLower(c.Label), query) {
				matches = append(matches, i)
			}
		}
	}
	filter()
	drawn := 0
	fmt.Fprint(t.out, "\x1b[?25l")
	defer fmt.Fprint(t.out, "\x1b[?25h")
	for {
		n := len(matches)
		at := min(n, selected+1)
		lines := []string{indent + t.Bold(title) + t.Dim(fmt.Sprintf("  %d/%d", at, n)), indent + "Search  " + truncate(query+"_", width-11)}
		page := min(12, height-6, n)
		start := min(max(0, selected-page/2), n-page)
		for j, i := range matches[start : start+page] {
			label := choices[i].Label
			if marks != nil {
				if marks[i] {
					label = "[x] " + label
				} else {
					label = "[ ] " + label
				}
			}
			row := "  " + truncate(label, width-5)
			if start+j == selected {
				row = t.mark("ask") + " " + t.Code(truncate(label, width-5))
			}
			lines = append(lines, indent+row)
		}
		hint := "↑/↓ move · Enter choose · Esc back"
		if marks != nil {
			hint = "Space toggle · Enter save · Esc back"
		}
		detail := "No matches"
		if n > 0 {
			detail = choices[matches[selected]].Detail
		}
		lines = append(lines, indent+t.Dim(truncate(detail, width-3)), indent+t.Dim(truncate(hint, width-3)))
		drawn = t.frame(drawn, lines)
		keys, err := next()
		if err != nil {
			keys = []key{keyCancel}
		}
		for _, k := range keys {
			n := len(matches)
			switch k {
			case keyEscape:
				if query != "" {
					query = ""
					filter()
					selected = 0
					continue
				}
				fallthrough
			case keyCancel:
				t.collapse(drawn, t.mark("warn"), title, "cancelled")
				return 0, ErrCancelled
			case keyUp, keyDown:
				if n > 0 {
					delta := 1
					if k == keyUp {
						delta = -1
					}
					selected = (selected + n + delta) % n
				}
			case keyToggle:
				if n > 0 && marks != nil {
					i := matches[selected]
					marks[i] = !marks[i]
				}
			case keyEnter:
				if n == 0 {
					continue
				}
				i := matches[selected]
				result := choices[i].Label
				if marks != nil {
					copy(checked, marks)
					result = "confirmed"
				}
				t.collapse(drawn, t.mark("ok"), title, result)
				return i, nil
			default:
				if k == keyBackspace && len(query) > 0 {
					query = query[:len(query)-1]
				} else if k >= 33 && k <= 126 && len(query) < 220 {
					query += strings.ToLower(string(rune(k)))
				} else {
					continue
				}
				filter()
				selected = 0
			}
		}
	}
}
