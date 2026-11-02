package review

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// reviewView is what the terminal renderer prints that the result itself does not
// carry: how the change was named and where the review was saved.
type reviewView struct {
	Scope    string // "main…HEAD", "--working" or two short commits, as `review` saw it
	Reviewer string // the reviewer's name, from headerReviewer
	ID       string // the saved review ID, or "" when history was unavailable
	Log      string // the path of the reviewer's own output for the run, or ""
	All      bool   // list the findings the verification pass left unconfirmed too
}

// Body text wraps to the terminal width, defaulting to 80 columns and never past 100,
// so long lines stay readable in a wide window and in a copied transcript.
const (
	defaultWidth = 80
	maxWidth     = 100
	minWidth     = 20
)

// renderWidth clamps a measured terminal width (0 when unknown) to the layout range.
func renderWidth(measured int) int {
	switch {
	case measured <= 0:
		return defaultWidth
	case measured > maxWidth:
		return maxWidth
	case measured < minWidth:
		return minWidth
	}
	return measured
}

// renderReview prints one review: a header naming what was reviewed, the verdict as a
// fact about coverage, each finding as `severity path:line`, its title, wrapped body
// and quoted line, with All the unconfirmed findings under their own heading, then
// what was withheld and, in the footer, how the verification pass went and where the
// review was saved. Styles and
// severity dots appear only when t is a color terminal; elsewhere the label is
// `[P0]`. Model and source text passes through term.Text, so nothing in it can
// move the cursor, and every line made of it is indented, so none can pass for a
// status line of our own.
func renderReview(out io.Writer, t *term.Term, width int, view reviewView, result engine.ReviewResult) error {
	rep := result.Report
	facts := engine.NewView(result)
	var text strings.Builder
	files := facts.Changed
	if files == 0 {
		files = facts.Reviewed
	}
	fmt.Fprintf(&text, "%s · %s · %s\n\n", t.Bold(term.Text(view.Scope)), plural(files, "file"), term.Text(view.Reviewer))
	writeVerdict(&text, t, width, rep, facts)
	if rep.Summary != "" {
		text.WriteString("\n" + wrap(oneParagraph(rep.Summary), width, "  ") + "\n")
	}
	for _, finding := range facts.Findings {
		text.WriteString("\n" + renderFinding(t, width, finding))
	}
	if v := result.Verification; view.All && v != nil && len(v.Unconfirmed) > 0 {
		fmt.Fprintf(&text, "\n%s  %s the verification pass did not confirm\n", t.Dim("unconfirmed"), plural(len(v.Unconfirmed), "finding"))
		if v.Summary != "" {
			text.WriteString(wrap(oneParagraph(v.Summary), width, "  ") + "\n")
		}
		for _, finding := range v.Unconfirmed {
			text.WriteString("\n" + renderFinding(t, width, finding))
		}
	}
	text.WriteString("\n")
	for _, group := range groupWithheld(facts.Withheld) {
		fmt.Fprintf(&text, "%s  %s (%s)\n", t.Dim("withheld"), term.Text(strings.Join(group.paths, ", ")), term.Text(group.reason))
	}
	if view.Log != "" {
		fmt.Fprintf(&text, "%s  %s\n", t.Dim("log"), view.Log)
	}
	footer := []string{elapsed(result.Stats.ElapsedMillis)}
	if result.Stats.UsageKnown {
		footer = append(footer, fmt.Sprintf("%d input tokens, %d completion tokens", result.Stats.PromptTokens, result.Stats.CompletionTokens))
	}
	if facts.Verification != "" {
		footer = append(footer, term.Text(facts.Verification))
	}
	if view.ID != "" {
		footer = append(footer, "saved as "+view.ID, "diffuse review show "+view.ID)
	}
	text.WriteString(t.Dim(strings.Join(footer, " · ")) + "\n")
	_, err := io.WriteString(out, text.String())
	return err
}

// writeVerdict states coverage as a fact: how many issues in how many of the changed
// files, with withheld files counted calmly rather than as a failure. The line follows
// the report's outcome, never the counts alone: a partial review says so and gives its
// reason even when every changed file is listed as reviewed, and a failed or cancelled
// review says so with the reason. The reason is model text, so it is collapsed to one
// paragraph and indented under the verdict.
func writeVerdict(text *strings.Builder, t *term.Term, width int, rep report.Report, facts engine.View) {
	switch rep.Outcome {
	case report.Failed, report.Cancelled:
		text.WriteString(t.Bold("Review "+string(rep.Outcome)) + "\n")
		if rep.Reason != "" && !strings.EqualFold(rep.Reason, "Review "+string(rep.Outcome)) {
			text.WriteString(wrap(oneParagraph(rep.Reason), width, "  ") + "\n")
		}
		return
	}
	coverage := plural(facts.Reviewed, "file")
	if facts.Changed > 0 {
		coverage = fmt.Sprintf("%d of %s", facts.Reviewed, plural(facts.Changed, "file"))
	}
	verdict := "No issues found in " + coverage
	if n := len(facts.Findings); n > 0 {
		verdict = plural(n, "issue") + " in " + coverage
	}
	partial := rep.Outcome == report.Partial
	if partial {
		verdict = "Partial review · " + strings.ToLower(verdict[:1]) + verdict[1:]
	}
	withheld := ""
	if n := len(facts.Withheld); n > 0 {
		withheld = "   " + plural(n, "file") + " withheld"
	}
	switch {
	case len(facts.Findings) > 0:
		text.WriteString(t.Bold(verdict) + withheld + "\n")
	case withheld == "":
		text.WriteString(t.Bold(verdict+".") + " This is not proof the change is correct.\n")
	default:
		text.WriteString(t.Bold(verdict) + withheld + "\nThis is not proof the change is correct.\n")
	}
	if partial && rep.Reason != "" {
		text.WriteString(wrap(oneParagraph(rep.Reason), width, "  ") + "\n")
	}
}

// oneParagraph collapses newlines and runs of whitespace, so a summary or reason is one
// paragraph however the model laid it out.
func oneParagraph(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// renderFinding draws one finding: the severity label and bold location on one line,
// the title, the wrapped body, then the quoted line behind a line-number gutter.
func renderFinding(t *term.Term, width int, finding report.Finding) string {
	var text strings.Builder
	label := severityLabel(t, finding.Severity)
	fmt.Fprintf(&text, "%s%s\n", label, t.Bold(fmt.Sprintf("%s:%d", term.Text(finding.Path), finding.Line)))
	fmt.Fprintf(&text, "  %s\n", term.Text(finding.Title))
	text.WriteString(wrap(finding.Body, width, "  ") + "\n")
	fmt.Fprintf(&text, "\n  %s %s\n", t.Dim(strconv.Itoa(finding.Line)+" │"), term.Text(strings.Trim(finding.Evidence, " \t")))
	return text.String()
}

// severityLabel is the prefix of a finding's first line: a colored dot and the badge
// (`● P0`) on a color terminal, `[P0]` elsewhere, and nothing for an unrated finding
// beyond the dot.
func severityLabel(t *term.Term, severity report.Severity) string {
	if !t.Colored() {
		if severity == "" {
			return ""
		}
		return "[" + string(severity) + "] "
	}
	paint := map[report.Severity]func(string) string{report.P0: t.Red, report.P1: t.Yellow, report.P2: t.Blue}[severity]
	if paint == nil {
		return t.Dim("●") + " "
	}
	return paint("●") + " " + paint(string(severity)) + " "
}

// withheldGroup is the paths withheld for one reason, in first-seen order.
type withheldGroup struct {
	reason string
	paths  []string
}

func groupWithheld(exclusions []capture.Exclusion) []withheldGroup {
	var groups []withheldGroup
	index := map[string]int{}
	for _, exclusion := range exclusions {
		i, seen := index[exclusion.Reason]
		if !seen {
			i = len(groups)
			index[exclusion.Reason] = i
			groups = append(groups, withheldGroup{reason: exclusion.Reason})
		}
		groups[i].paths = append(groups[i].paths, exclusion.Path)
	}
	return groups
}

// wrap neutralizes text and breaks it into lines of at most width display columns,
// every line (continuations included) starting with indent. Paragraph breaks in the
// text are kept; a word wider than a line is broken across lines.
func wrap(text string, width int, indent string) string {
	var out []string
	limit := max(width-displayWidth(indent), 1)
	blank := false
	for _, paragraph := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		words := strings.Fields(term.Text(paragraph))
		if len(words) == 0 {
			blank = len(out) > 0
			continue
		}
		if blank {
			out = append(out, "")
			blank = false
		}
		line, used := "", 0
		for _, word := range words {
			for _, piece := range pieces(word, limit) {
				w := displayWidth(piece)
				switch {
				case line == "":
					line, used = piece, w
				case used+1+w > limit:
					out = append(out, indent+line)
					line, used = piece, w
				default:
					line += " " + piece
					used += 1 + w
				}
			}
		}
		out = append(out, indent+line)
	}
	return strings.Join(out, "\n")
}

// pieces splits a word wider than limit columns into chunks of at most limit, never
// in front of a zero-width mark, so a combining sequence stays with its base.
func pieces(word string, limit int) []string {
	if displayWidth(word) <= limit {
		return []string{word}
	}
	var out []string
	start, used := 0, 0
	for i, r := range word {
		w := runeWidth(r)
		if w > 0 && used+w > limit && i > start {
			out = append(out, word[start:i])
			start, used = i, 0
		}
		used += w
	}
	return append(out, word[start:])
}

// displayWidth is the terminal columns text takes once it has passed term.Text.
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		width += runeWidth(r)
	}
	return width
}

// runeWidth is the columns one printable rune takes: 0 for a combining mark, 2 for an
// East Asian wide or fullwidth character and for emoji, 1 for everything else.
func runeWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me):
		return 0
	case unicode.Is(wide, r):
		return 2
	}
	return 1
}

// wide is the two-column set: the East Asian Wide and Fullwidth blocks (CJK ideographs,
// kana, Hangul, fullwidth forms) and the emoji that terminals draw two columns wide.
// It is deliberately a short table, not the full East Asian Width property.
var wide = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x1100, Hi: 0x115F, Stride: 1}, // Hangul Jamo
		{Lo: 0x231A, Hi: 0x231B, Stride: 1}, {Lo: 0x2329, Hi: 0x232A, Stride: 1}, {Lo: 0x23E9, Hi: 0x23EC, Stride: 1}, {Lo: 0x23F0, Hi: 0x23F0, Stride: 1}, {Lo: 0x23F3, Hi: 0x23F3, Stride: 1},
		{Lo: 0x25FD, Hi: 0x25FE, Stride: 1}, {Lo: 0x2614, Hi: 0x2615, Stride: 1}, {Lo: 0x2648, Hi: 0x2653, Stride: 1}, {Lo: 0x267F, Hi: 0x267F, Stride: 1}, {Lo: 0x2693, Hi: 0x2693, Stride: 1},
		{Lo: 0x26A1, Hi: 0x26A1, Stride: 1}, {Lo: 0x26AA, Hi: 0x26AB, Stride: 1}, {Lo: 0x26BD, Hi: 0x26BE, Stride: 1}, {Lo: 0x26C4, Hi: 0x26C5, Stride: 1}, {Lo: 0x26CE, Hi: 0x26CE, Stride: 1},
		{Lo: 0x26D4, Hi: 0x26D4, Stride: 1}, {Lo: 0x26EA, Hi: 0x26EA, Stride: 1}, {Lo: 0x26F2, Hi: 0x26F3, Stride: 1}, {Lo: 0x26F5, Hi: 0x26F5, Stride: 1}, {Lo: 0x26FA, Hi: 0x26FA, Stride: 1},
		{Lo: 0x26FD, Hi: 0x26FD, Stride: 1}, {Lo: 0x2705, Hi: 0x2705, Stride: 1}, {Lo: 0x270A, Hi: 0x270B, Stride: 1}, {Lo: 0x2728, Hi: 0x2728, Stride: 1}, {Lo: 0x274C, Hi: 0x274C, Stride: 1},
		{Lo: 0x274E, Hi: 0x274E, Stride: 1}, {Lo: 0x2753, Hi: 0x2755, Stride: 1}, {Lo: 0x2757, Hi: 0x2757, Stride: 1}, {Lo: 0x2795, Hi: 0x2797, Stride: 1}, {Lo: 0x27B0, Hi: 0x27B0, Stride: 1},
		{Lo: 0x27BF, Hi: 0x27BF, Stride: 1}, {Lo: 0x2B1B, Hi: 0x2B1C, Stride: 1}, {Lo: 0x2B50, Hi: 0x2B50, Stride: 1}, {Lo: 0x2B55, Hi: 0x2B55, Stride: 1},
		{Lo: 0x2E80, Hi: 0x303E, Stride: 1},                                      // CJK radicals and punctuation
		{Lo: 0x3041, Hi: 0x33FF, Stride: 1},                                      // kana, bopomofo, Hangul compatibility, enclosed CJK
		{Lo: 0x3400, Hi: 0x4DBF, Stride: 1}, {Lo: 0x4E00, Hi: 0x9FFF, Stride: 1}, // CJK ideographs
		{Lo: 0xA000, Hi: 0xA4CF, Stride: 1},                                      // Yi
		{Lo: 0xA960, Hi: 0xA97F, Stride: 1}, {Lo: 0xAC00, Hi: 0xD7A3, Stride: 1}, // Hangul
		{Lo: 0xF900, Hi: 0xFAFF, Stride: 1}, {Lo: 0xFE10, Hi: 0xFE19, Stride: 1}, {Lo: 0xFE30, Hi: 0xFE6F, Stride: 1}, // CJK compatibility
		{Lo: 0xFF00, Hi: 0xFF60, Stride: 1}, {Lo: 0xFFE0, Hi: 0xFFE6, Stride: 1}, // fullwidth forms
	},
	R32: []unicode.Range32{
		{Lo: 0x16FE0, Hi: 0x16FE4, Stride: 1}, {Lo: 0x17000, Hi: 0x18AFF, Stride: 1}, {Lo: 0x1B000, Hi: 0x1B2FF, Stride: 1}, // Tangut, kana supplements
		{Lo: 0x1F004, Hi: 0x1F004, Stride: 1}, {Lo: 0x1F0CF, Hi: 0x1F0CF, Stride: 1}, {Lo: 0x1F18E, Hi: 0x1F18E, Stride: 1}, {Lo: 0x1F191, Hi: 0x1F19A, Stride: 1},
		{Lo: 0x1F200, Hi: 0x1F251, Stride: 1}, {Lo: 0x1F300, Hi: 0x1F64F, Stride: 1}, {Lo: 0x1F680, Hi: 0x1F6FF, Stride: 1}, {Lo: 0x1F7E0, Hi: 0x1F7EB, Stride: 1},
		{Lo: 0x1F90C, Hi: 0x1F9FF, Stride: 1}, {Lo: 0x1FA70, Hi: 0x1FAFF, Stride: 1}, // emoji
		{Lo: 0x20000, Hi: 0x2FFFD, Stride: 1}, {Lo: 0x30000, Hi: 0x3FFFD, Stride: 1}, // CJK extensions
	},
}

// plural counts a noun: "1 file", "2 files", "3 issues".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// elapsed formats a duration for the footer: "34s", "1m 02s", "1h 02m 03s".
func elapsed(millis int64) string {
	seconds := millis / 1000
	switch {
	case seconds >= 3600:
		return fmt.Sprintf("%dh %02dm %02ds", seconds/3600, seconds%3600/60, seconds%60)
	case seconds >= 60:
		return fmt.Sprintf("%dm %02ds", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%ds", seconds)
}

// headerReviewer names the reviewer for the header: the diffuse reviewer by its model,
// with "bash" after it when it worked through the sandboxed shell, an agent by its
// kind and, when one was chosen, its model.
func headerReviewer(p engine.Profile) string {
	if p.Endpoint != "" {
		if strings.HasPrefix(p.Tools, "bash") {
			return p.Model + " · bash"
		}
		return p.Model
	}
	name := strings.TrimSuffix(p.Adapter, "-agent-v1")
	if p.Model != "" {
		name += " " + p.Model
	}
	return name
}
