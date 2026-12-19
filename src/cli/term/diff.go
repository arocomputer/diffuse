package term

import (
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Side styles the changed rows of a diff: a mark at the left edge, the line
// number and the code, with the words that changed standing out. Truecolor
// terminals tint the whole row. Without color, the mark is + or -.
type Side struct {
	Mark             string
	Tinted           bool
	edge, code, word lipgloss.Style
}

// Added and Removed return the styles for either side of a change.
func (t *Term) Added() Side   { return t.side("+", "▌", success, darkAdded, lightAdded) }
func (t *Term) Removed() Side { return t.side("-", "┇", danger, darkRemoved, lightRemoved) }

// tint is the ink, edge, row and changed-word colors of one side.
type tint struct{ ink, edge, row, word string }

var (
	darkAdded    = tint{"#E8E8E8", "#7FD69B", "#22342B", "#375641"}
	lightAdded   = tint{"#1F1F1F", "#1A7F42", "#E5F6EB", "#B7E5C6"}
	darkRemoved  = tint{"#E8E8E8", "#F47F78", "#392426", "#633638"}
	lightRemoved = tint{"#1F1F1F", "#C4302B", "#FDEBEB", "#F8C9C7"}
)

func (t *Term) side(sign, bar string, plain lipgloss.Style, dark, light tint) Side {
	if !t.color {
		return Side{Mark: sign}
	}
	if colorprofile.Env(os.Environ()) != colorprofile.TrueColor {
		return Side{Mark: bar, edge: plain, word: plain}
	}
	c := dark
	if lightBackground() {
		c = light
	}
	row := lipgloss.NewStyle().Background(lipgloss.Color(c.row))
	code := row.Foreground(lipgloss.Color(c.ink))
	return Side{
		Mark: bar, Tinted: true,
		edge: row.Foreground(lipgloss.Color(c.edge)),
		code: code,
		word: code.Background(lipgloss.Color(c.word)),
	}
}

// lightBackground trusts only what the terminal advertises. Asking it can leave
// a reply queued for the next prompt on a slow connection.
func lightBackground() bool {
	bg := os.Getenv("COLORFGBG")
	return strings.HasSuffix(bg, ";15") || strings.HasSuffix(bg, ";7")
}

// Edge styles the mark and line number.
func (s Side) Edge(t *Term, text string, bold bool) string { return t.style(s.edge.Bold(bold), text) }

// Code styles code both sides share, and the space after it.
func (s Side) Code(t *Term, text string) string { return t.style(s.code, text) }

// Word styles code only this side has.
func (s Side) Word(t *Term, text string) string { return t.style(s.word, text) }
