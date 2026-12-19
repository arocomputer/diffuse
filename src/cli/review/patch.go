package review

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// span is a byte range of one line of code.
type span struct{ start, end int }

// renderPatch draws the lines around a finding with one line number each: the
// new file's, or the old file's for a removed line. The cited line wraps so it
// can be read whole; others are cut to the width.
func renderPatch(t *term.Term, width int, rows []capture.DiffLine, f report.Finding) string {
	var b strings.Builder
	digits, indent := 1, width
	code := make([]string, len(rows))
	for i, r := range rows {
		code[i] = strings.TrimRight(term.Text(strings.TrimSuffix(r.Text, "\r")), " ")
		if code[i] != "" {
			indent = min(indent, len(code[i])-len(strings.TrimLeft(code[i], " ")))
		}
		digits = max(digits, len(strconv.Itoa(max(r.Head, r.Base))))
	}
	for i := range code {
		code[i] = code[i][min(len(code[i]), indent):]
	}
	changed := changedWords(rows, code)
	room := max(1, width-digits-8)
	for i, r := range rows {
		context := r.Base != 0 && r.Head != 0
		if (i == 0 || i == len(rows)-1) && context && code[i] == "" {
			continue
		}
		number := fmt.Sprintf("%*d", digits, r.Head)
		if context {
			line := "      " + t.Dim(number) + "  " + ansi.Truncate(code[i], room, "…")
			b.WriteString(strings.TrimRight(line, " ") + "\n")
			continue
		}
		side, cited := t.Added(), r.Head == f.Line && !f.Removed
		if r.Head == 0 {
			number = fmt.Sprintf("%*d", digits, r.Base)
			side, cited = t.Removed(), r.Base == f.Line && f.Removed
		}
		parts := []string{code[i]}
		if cited {
			parts = term.Hardwrap(code[i], room)
		} else if term.Cells(code[i]) > room {
			parts[0] = ansi.Truncate(code[i], room-1, "")
		}
		offset, mark := 0, side.Mark
		for _, part := range parts {
			text := styleWords(t, side, part, offset, changed[i])
			offset += len(part)
			if !cited && offset < len(code[i]) {
				text += side.Code(t, "…")
			}
			if side.Tinted {
				text += side.Code(t, strings.Repeat(" ", max(0, room-term.Cells(text))))
			}
			line := "    " + side.Edge(t, mark+" "+number, cited) + side.Code(t, "  ") + text
			b.WriteString(strings.TrimRight(line, " ") + "\n")
			number = strings.Repeat(" ", digits)
			if !t.Colored() {
				mark = " " // a second + or - would read as another line
			}
		}
	}
	return b.String()
}

// styleWords styles part, which starts offset bytes into its line.
func styleWords(t *term.Term, side term.Side, part string, offset int, words []span) string {
	var b strings.Builder
	at := 0
	for _, w := range words {
		start, end := min(max(w.start-offset, at), len(part)), min(max(w.end-offset, at), len(part))
		b.WriteString(side.Code(t, part[at:start]) + side.Word(t, part[start:end]))
		at = end
	}
	return b.String() + side.Code(t, part[at:])
}

// changedWords finds what differs inside edited lines. It compares lines only
// where a run of removed lines is followed by as many added ones, so each has
// an obvious counterpart.
func changedWords(rows []capture.DiffLine, code []string) [][]span {
	words := make([][]span, len(rows))
	for i := 0; i < len(rows); {
		removed := i
		for i < len(rows) && rows[i].Head == 0 {
			i++
		}
		added := i
		for i < len(rows) && rows[i].Base == 0 {
			i++
		}
		if n := added - removed; n > 0 && n == i-added {
			for k := range n {
				words[removed+k], words[added+k] = compareWords(code[removed+k], code[added+k])
			}
		}
		if i == removed {
			i++
		}
	}
	return words
}

var wordPattern = regexp.MustCompile(`[\p{L}\p{N}_]+|\s+|.`)

// maxWords bounds the comparison, which grows with the product of both lines.
const maxWords = 400

// compareWords returns the parts of each line the other lacks, or nothing when
// the lines have too little in common for that to help.
func compareWords(before, after string) (removed, added []span) {
	a, b := wordPattern.FindAllStringIndex(before, maxWords+1), wordPattern.FindAllStringIndex(after, maxWords+1)
	if len(a) > maxWords || len(b) > maxWords {
		return nil, nil
	}
	same := func(i, j int) bool { return before[a[i][0]:a[i][1]] == after[b[j][0]:b[j][1]] }
	// common[i][j] is the most text a[i:] and b[j:] share, in order.
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			common[i][j] = max(common[i+1][j], common[i][j+1])
			if same(i, j) {
				size := len(strings.TrimSpace(before[a[i][0]:a[i][1]]))
				common[i][j] = max(common[i][j], size+common[i+1][j+1])
			}
		}
	}
	letters := func(s string) int { return len(strings.Join(strings.Fields(s), "")) }
	if 2*common[0][0] < max(letters(before), letters(after)) {
		return nil, nil
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && same(i, j):
			i, j = i+1, j+1
		case j == len(b) || i < len(a) && common[i+1][j] >= common[i][j+1]:
			removed = addWord(removed, before, a[i])
			i++
		default:
			added = addWord(added, after, b[j])
			j++
		}
	}
	return removed, added
}

// addWord adds a word to spans, joining it to the last when only space parts them.
func addWord(spans []span, line string, word []int) []span {
	if strings.TrimSpace(line[word[0]:word[1]]) == "" {
		return spans
	}
	if n := len(spans); n > 0 && strings.TrimSpace(line[spans[n-1].end:word[0]]) == "" {
		spans[n-1].end = word[1]
		return spans
	}
	return append(spans, span{word[0], word[1]})
}
