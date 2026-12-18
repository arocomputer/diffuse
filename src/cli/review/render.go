package review

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/home"
)

type reviewView struct {
	Scope string
	ID    string
	Log   string
	All   bool // include unconfirmed findings
}

const (
	defaultWidth = 80
	maxWidth     = 100
	minWidth     = 20
)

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

// renderReview escapes source and model text and indents it separately from status lines.
func renderReview(out io.Writer, t *term.Term, width int, view reviewView, result engine.ReviewResult) error {
	rep := result.Report
	facts := engine.NewView(result)
	var text strings.Builder
	if rep.Title != "" {
		text.WriteString(t.Bold(wrap(oneParagraph(rep.Title), width, "  ")) + "\n")
	}
	model := result.Profile.Model
	meta := view.Scope
	if meta == "" {
		meta = model
	} else if model != "" {
		meta += " · " + model
	}
	if meta != "" {
		text.WriteString(t.Dim(wrap(meta, width, "  ")) + "\n\n")
	}
	if rep.Summary != "" {
		text.WriteString(wrap(oneParagraph(rep.Summary), width, "  ") + "\n\n")
	}
	writeVerdict(&text, t, width, rep, facts)
	for _, check := range rep.Rechecks {
		status := term.Text(check.Status)
		indent := strings.Repeat(" ", displayWidth(status)+2)
		previous := wrap(oneParagraph(check.Previous), width, indent)
		text.WriteString("\n" + t.Bold(status) + "  " + strings.TrimPrefix(previous, indent) + "\n")
		if check.Line > 0 {
			text.WriteString(wrap(fmt.Sprintf("%s:%d  %s", check.Path, check.Line, check.Reason), width, "  ") + "\n")
		}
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
	if len(facts.Withheld) > 0 {
		text.WriteString("\n" + t.Bold("Withheld") + "\n")
		for _, group := range groupWithheld(facts.Withheld) {
			text.WriteString(wrap(strings.Join(group.paths, ", ")+" · "+group.reason, width, "  ") + "\n")
		}
	}
	footer := []string{elapsed(result.Stats.ElapsedMillis)}
	if result.Stats.UsageKnown {
		footer = append(footer, fmt.Sprintf("%d tokens in · %d out", result.Stats.PromptTokens, result.Stats.CompletionTokens))
	}
	if facts.Verification != "" {
		footer = append(footer, facts.Verification)
	}
	text.WriteString("\n" + t.Dim(wrap(strings.Join(footer, " · "), width, "")) + "\n")
	if view.Log != "" {
		text.WriteString(t.Dim(wrap("Log · "+view.Log, width, "")) + "\n")
	}
	if view.ID != "" {
		text.WriteString(t.Code(wrap("diffuse review show "+view.ID, width, "")) + "\n")
	}
	_, err := io.WriteString(out, text.String())
	return err
}

func writeVerdict(text *strings.Builder, t *term.Term, width int, rep report.Report, facts engine.View) {
	verdict := "Review " + string(rep.Outcome)
	switch rep.Outcome {
	case report.Completed, report.Partial:
		var parts []string
		if rep.Outcome == report.Partial {
			parts = append(parts, "Partial review")
		}
		if n := rep.IssueCount(); n > 0 {
			parts = append(parts, plural(n, "issue"))
		} else if rep.Outcome == report.Completed {
			parts = append(parts, "No findings recorded")
		}
		verdict = strings.Join(parts, " · ")
		coverage := facts.Coverage() + " reviewed"
		if displayWidth(verdict+" · "+coverage) > width {
			verdict += "\n" + coverage
		} else {
			verdict += " · " + coverage
		}
	}
	text.WriteString(t.Bold(wrap(verdict, width, "")) + "\n")
	if rep.Outcome != report.Completed && rep.Reason != "" && !strings.EqualFold(rep.Reason, verdict) {
		text.WriteString(wrap(oneParagraph(rep.Reason), width, "  ") + "\n")
	}
}

func oneParagraph(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func renderFinding(t *term.Term, width int, finding report.Finding) string {
	var text strings.Builder
	label := severityLabel(t, finding.Severity)
	indent := "  "
	if finding.Severity != "" {
		indent = strings.Repeat(" ", displayWidth(string(finding.Severity))+3)
	}
	title := wrap(oneParagraph(finding.Title), width, indent)
	if label != "" {
		title = strings.TrimPrefix(title, indent)
	}
	text.WriteString(label + t.Bold(title) + "\n")
	location := fmt.Sprintf("%s:%d%s", finding.Path, finding.Line, finding.SideLabel())
	text.WriteString(t.Code(wrap(location, width, "  ")) + "\n")
	text.WriteString(wrap(finding.Body, width, "  ") + "\n\n")
	if finding.Recording != "" {
		dir, _ := home.Dir()
		fmt.Fprintf(&text, "  Recording · %s\n", term.Text(filepath.Join(dir, "videos", finding.Recording)))
	}
	number := strconv.Itoa(finding.Line)
	evidence := term.Text(strings.Trim(finding.Evidence, " \t"))
	for _, line := range pieces(evidence, max(1, width-len(number)-5)) {
		fmt.Fprintf(&text, "  %s %s\n", t.Dim(number+" │"), strings.TrimRight(line, " "))
		number = strings.Repeat(" ", len(number))
	}
	return text.String()
}

func severityLabel(t *term.Term, severity report.Severity) string {
	if !t.Colored() {
		if severity == "" {
			return ""
		}
		return "[" + string(severity) + "] "
	}
	paint := map[report.Severity]func(string) string{report.P0: t.Danger, report.P1: t.Warning, report.P2: t.Info}[severity]
	if paint == nil {
		return t.Dim("●") + " "
	}
	return paint("●") + " " + paint(string(severity)) + " "
}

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

// pieces splits long words without separating combining marks from their base.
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

func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		width += runeWidth(r)
	}
	return width
}

func runeWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me):
		return 0
	case unicode.Is(wide, r):
		return 2
	}
	return 1
}

// wide approximates two-column characters in common terminals.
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

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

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
