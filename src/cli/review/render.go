package review

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
	"github.com/arocomputer/diffuse/src/store/home"
)

type reviewView struct {
	Transcript     string
	Verbose        bool
	PullRequestURL string
	Scope          string
	ID             string
	Log            string
	All            bool // include unconfirmed findings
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

func writeLink(text *strings.Builder, t *term.Term, width int, link string) {
	if link == "" {
		return
	}
	if !t.Colored() || term.Text(link) != link || (!strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://")) {
		text.WriteString(wrap(link, width, "  ") + "\n")
		return
	}
	for _, line := range term.Hardwrap(link, width-2) {
		text.WriteString("  " + ansi.SetHyperlink(link) + t.Code(line) + ansi.ResetHyperlink() + "\n")
	}
}

func renderReview(out io.Writer, t *term.Term, width int, view reviewView, result engine.ReviewResult) error {
	rep := result.Report
	facts := engine.NewView(result)
	var text strings.Builder
	text.WriteString(view.Transcript)
	if t.Interactive() || view.Transcript != "" {
		text.WriteByte('\n')
	}
	title := oneParagraph(rep.Title)
	if title == "" {
		title = "Code review"
	}
	text.WriteString(t.Bold(wrap(title, width, "  ")) + "\n")
	writeLink(&text, t, width, view.PullRequestURL)
	if rep.Outcome != report.Completed && facts.Assessment != "" {
		paint := t.Danger
		if rep.Outcome == report.Partial {
			paint = t.Warning
		}
		text.WriteString("\n" + paint(t.Bold(wrap(facts.Assessment, width, "  "))) + "\n")
		if rep.Reason != "" && !strings.EqualFold(rep.Reason, facts.Assessment) {
			text.WriteString(wrap(oneParagraph(rep.Reason), width, "    ") + "\n")
		}
	}
	if rep.Summary != "" {
		text.WriteString("\n" + wrap(oneParagraph(rep.Summary), width, "  ") + "\n")
	}
	if rep.Outcome == report.Completed || facts.Issues != "" {
		heading := facts.Assessment
		if rep.Outcome != report.Completed {
			heading = "Findings"
		}
		if facts.Issues != "" {
			if term.Cells(heading+" · "+facts.Issues)+2 <= width {
				heading += " · " + facts.Issues
			} else {
				heading += "\n" + facts.Issues
			}
		}
		text.WriteString("\n" + t.Bold(wrap(heading, width, "  ")) + "\n")
	}
	for i, finding := range facts.Findings {
		text.WriteString("\n" + renderFinding(t, width, i+1, finding, result.Excerpts.For(finding), view.PullRequestURL, rep.Identity))
	}
	if len(rep.Rechecks) > 0 {
		text.WriteString("\n  " + t.Bold("Previous findings") + "\n")
		for _, check := range rep.Rechecks {
			status := term.Text(check.Status)
			indent := strings.Repeat(" ", term.Cells(status)+6)
			previous := wrap(oneParagraph(check.Previous), width, indent)
			text.WriteString("\n    " + t.Bold(status) + "  " + strings.TrimPrefix(previous, indent) + "\n")
			if check.Line > 0 {
				text.WriteString(t.Code(wrap(fmt.Sprintf("%s:%d", check.Path, check.Line), width, "    ")) + "\n")
				text.WriteString(wrap(oneParagraph(check.Reason), width, "    ") + "\n")
			}
		}
	}
	if v := result.Verification; view.All && v != nil && len(v.Unconfirmed) > 0 {
		text.WriteString("\n" + t.Bold(wrap(fmt.Sprintf("Unconfirmed findings (%d)", len(v.Unconfirmed)), width, "  ")) + "\n")
		if v.Summary != "" {
			text.WriteString(wrap(oneParagraph(v.Summary), width, "    ") + "\n")
		}
		for _, finding := range v.Unconfirmed {
			text.WriteString("\n" + renderFinding(t, width, 0, finding, result.Excerpts.For(finding), view.PullRequestURL, rep.Identity))
		}
	}
	writeDetails(&text, t, width, view, result, facts)
	_, err := io.WriteString(out, text.String())
	return err
}

func writeDetails(text *strings.Builder, t *term.Term, width int, view reviewView, result engine.ReviewResult, facts engine.View) {
	text.WriteByte('\n')
	detail := func(label, value string) {
		prefix := "  " + t.Dim(fmt.Sprintf("%-11s", label))
		indent := strings.Repeat(" ", term.Cells(prefix))
		content := wrap(value, width, indent)
		if width < 52 && strings.Contains(content, "\n") {
			prefix = "  " + t.Dim(label) + "\n"
			content = wrap(value, width, "    ")
		} else {
			content = strings.TrimPrefix(content, indent)
		}
		if label == "Next" {
			content = t.Code(content)
		}
		text.WriteString(prefix + content + "\n")
	}
	if result.Report.Outcome == report.Completed || result.Report.Outcome == report.Partial {
		detail("Coverage", facts.Coverage()+" reviewed")
	}
	for _, group := range groupWithheld(facts.Withheld) {
		detail("Withheld", strings.Join(group.paths, ", ")+" · "+group.reason)
	}
	if facts.Verification != "" {
		detail("Checks", oneParagraph(facts.Verification))
	}
	var run []string
	if view.Scope != "" {
		run = append(run, oneParagraph(view.Scope))
	}
	if result.Profile.Model != "" && view.Transcript == "" {
		run = append(run, oneParagraph(result.Profile.Model))
	}
	if view.Transcript == "" {
		run = append(run, elapsed(result.Stats.ElapsedMillis))
	}
	if len(run) > 0 {
		detail("Review", strings.Join(run, " · "))
	}
	if len(facts.Files) > 1 && (view.Verbose || len(facts.Findings) > 3) {
		var files []string
		for _, file := range facts.Files[:min(3, len(facts.Files))] {
			files = append(files, fmt.Sprintf("%s (%d)", file.Path, file.Issues))
		}
		if len(facts.Files) > 3 {
			files = append(files, fmt.Sprintf("+%d more", len(facts.Files)-3))
		}
		detail("Issues in", strings.Join(files, ", "))
	}
	if v := result.Verification; v != nil && v.Profile != nil && v.Profile.Digest != result.Profile.Digest {
		detail("Verifier", oneParagraph(v.Profile.Model))
	}
	if view.Verbose {
		detail("Activity", fmt.Sprintf("%s · %s · %d retries", plural(result.Stats.Requests, "request"), plural(result.Stats.ToolCalls, "tool call"), result.Stats.Retries))
		if model := result.Stats.ReportedModel; model != "" && model != result.Profile.Model {
			detail("Reported", model)
		}
	}
	if view.Verbose && result.Stats.UsageKnown {
		detail("Tokens", fmt.Sprintf("%d in · %d out", result.Stats.PromptTokens, result.Stats.CompletionTokens))
	}
	if view.Verbose && view.Log != "" {
		detail("Log", view.Log)
	}
	if view.ID != "" && view.Verbose {
		detail("Review ID", view.ID)
	}
	if view.ID != "" && view.PullRequestURL == "" && canRecheck(result.Report) {
		detail("Next", "diffuse recheck")
	}
}

func oneParagraph(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func renderFinding(t *term.Term, width, index int, finding report.Finding, rows []capture.DiffLine, pull string, id report.ChangeIdentity) string {
	var text strings.Builder
	label := severityLabel(t, finding.Severity)
	prefix := "    "
	if index > 0 {
		prefix = "  " + t.Dim(fmt.Sprintf("%d.", index)) + " "
	}
	indent := strings.Repeat(" ", term.Cells(prefix)+term.Cells(label))
	title := wrap(oneParagraph(finding.Title), width, indent)
	text.WriteString(prefix + label + t.Bold(strings.TrimPrefix(title, indent)) + "\n")
	location := fmt.Sprintf("%s:%d%s", finding.Path, finding.Line, finding.SideLabel())
	link := github.FindingURL(pull, id, finding)
	for _, line := range term.Hardwrap(term.Text(location), width-4) {
		line = t.Code(line)
		if link != "" && t.Colored() && term.Text(link) == link {
			line = ansi.SetHyperlink(link) + line + ansi.ResetHyperlink()
		}
		text.WriteString("    " + line + "\n")
	}
	text.WriteString(wrap(finding.Body, width, "    ") + "\n\n")
	if finding.Recording != "" {
		dir, _ := home.Dir()
		text.WriteString(wrap("Recording · "+filepath.Join(dir, "data", "recordings", finding.Recording), width, "    ") + "\n")
	}
	if len(rows) > 0 {
		text.WriteString(renderPatch(t, width, rows, finding))
		return text.String()
	}
	number := strconv.Itoa(finding.Line)
	evidence := term.Text(strings.Trim(finding.Evidence, " \t"))
	for _, line := range term.Hardwrap(evidence, max(1, width-len(number)-7)) {
		fmt.Fprintf(&text, "    %s %s\n", t.Dim(number+" │"), strings.TrimRight(line, " "))
		number = strings.Repeat(" ", len(number))
	}
	return text.String()
}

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
	number := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", digits)
		}
		return fmt.Sprintf("%*d", digits, n)
	}
	for i, r := range rows {
		if (i == 0 || i == len(rows)-1) && r.Base != 0 && r.Head != 0 && code[i] == "" {
			continue
		}
		gutter := number(r.Base) + " " + number(r.Head)
		sign := " "
		if r.Base == 0 {
			sign = "+"
		} else if r.Head == 0 {
			sign = "-"
		}
		if width < 50 {
			gutter = number(r.Head)
			if r.Head == 0 {
				gutter = number(r.Base)
			}
		}
		active := r.Head == f.Line && r.Base == 0 && !f.Removed || r.Base == f.Line && r.Head == 0 && f.Removed
		prefix := "    " + t.Dim(gutter) + "  "
		if active {
			prefix = "  " + t.Code("›") + " " + t.Bold(gutter) + "  "
		}
		room := max(1, width-term.Cells(prefix)-2)
		line := code[i][min(len(code[i]), indent):]
		if !active {
			line = ansi.Truncate(line, room, "…")
		}
		for _, part := range term.Hardwrap(line, room) {
			b.WriteString(strings.TrimRight(prefix+t.Diff(sign, part), " ") + "\n")
			prefix = strings.Repeat(" ", term.Cells(prefix))
			sign = " "
		}
	}
	return b.String()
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
	limit := max(width-term.Cells(indent), 1)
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
			for _, piece := range term.Hardwrap(word, limit) {
				w := term.Cells(piece)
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
