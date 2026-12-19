package review

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestCompareWordsFindsOnlyWhatChanged(t *testing.T) {
	for _, c := range []struct{ name, before, after, removed, added string }{
		{"words", "found := []Note{}", "var found []Note", ":=|{}", "var"},
		{"neighbours join", "open(path, two three)", "open(path, 2 3)", "two three", "2 3"},
		{"wide characters", `say("héllo", name)`, `say("wörld", name)`, "héllo", "wörld"},
		{"only added", "call(a)", "call(a, b)", "", ", b"},
		{"unrelated lines", "return nil", "for i := range items {", "", ""},
		{"too long to compare", strings.Repeat("a ", maxWords) + "x", strings.Repeat("a ", maxWords) + "y", "", ""},
	} {
		text := func(line string, spans []span) string {
			var words []string
			for _, s := range spans {
				words = append(words, line[s.start:s.end])
			}
			return strings.Join(words, "|")
		}
		removed, added := compareWords(c.before, c.after)
		if text(c.before, removed) != c.removed || text(c.after, added) != c.added {
			t.Errorf("%s: removed %q, added %q", c.name, text(c.before, removed), text(c.after, added))
		}
	}
}

func TestTintedRowsFillTheWidthAndKeepTheCitedLineWhole(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("NO_COLOR", "")
	before, after := `log("界界界界界界界界界界", first, second)`, `log("界界界界界界界界界界", first, third)`
	rows := []capture.DiffLine{{Base: 9, Text: before}, {Head: 9, Text: after}, {Base: 10, Head: 10, Text: "done()"}}
	out := renderPatch(term.With(&strings.Builder{}, true, true), 30, rows, report.Finding{Line: 9})
	var cited string
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		plain := ansi.Strip(line)
		if strings.Contains(line, "48;2;") && term.Cells(plain) != 30 {
			t.Errorf("a tinted row is %d columns, want 30: %q", term.Cells(plain), plain)
		}
		if code, ok := strings.CutPrefix(plain, "    ▌ "); ok {
			cited += strings.TrimRight(code[min(len(code), 4):], " ")
		}
	}
	if strings.ReplaceAll(cited, " ", "") != strings.ReplaceAll(after, " ", "") {
		t.Errorf("the cited line lost text: %q", cited)
	}
}
