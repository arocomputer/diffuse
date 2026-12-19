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
	"github.com/arocomputer/diffuse/src/store/home"
)

type reviewView struct {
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

func renderReview(out io.Writer, t *term.Term, width int, view reviewView, result engine.ReviewResult) error {
	rep := result.Report
	facts := engine.NewView(result)
	var text strings.Builder
	if t.Interactive() {
		text.WriteByte('\n')
	}
	title := oneParagraph(rep.Title)
	if title == "" {
		title = "Code review"
	}
	text.WriteString(t.Bold(wrap(title, width, "  ")) + "\n")
	if link := view.PullRequestURL; link != "" {
		if t.Colored() && term.Text(link) == link && (strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://")) {
			for _, line := range term.Hardwrap(link, width-2) {
				text.WriteString("  " + ansi.SetHyperlink(link) + t.Code(line) + ansi.ResetHyperlink() + "\n")
			}
		} else {
			text.WriteString("  " + term.Text(link) + "\n")
		}
	}
	if rep.Summary != "" {
		text.WriteString("\n" + wrap(oneParagraph(rep.Summary), width, "  ") + "\n")
	}

	switch rep.Outcome {
	case report.Completed:
		if rep.IssueCount() == 0 {
			text.WriteString("\n" + t.Bold(wrap("No findings recorded", width, "  ")) + "\n")
		}
	case report.Partial, report.Failed, report.Cancelled:
		status := "Review " + string(rep.Outcome)
		paint := t.Danger
		if rep.Outcome == report.Partial {
			status, paint = "Partial review", t.Warning
		}
		text.WriteString("\n  " + paint(t.Bold(status)) + "\n")
		if rep.Reason != "" && !strings.EqualFold(rep.Reason, status) {
			text.WriteString(wrap(oneParagraph(rep.Reason), width, "    ") + "\n")
		}
	}
	if len(facts.Findings) > 0 {
		fmt.Fprintf(&text, "\n  %s\n", t.Bold(fmt.Sprintf("Findings (%d)", len(facts.Findings))))
		for _, finding := range facts.Findings {
			text.WriteString("\n" + renderFinding(t, width, finding))
		}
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
			text.WriteString("\n" + renderFinding(t, width, finding))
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
		if label == "Reopen" {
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
	if result.Profile.Model != "" {
		run = append(run, oneParagraph(result.Profile.Model))
	}
	run = append(run, elapsed(result.Stats.ElapsedMillis))
	detail("Review", strings.Join(run, " · "))
	if v := result.Verification; v != nil && v.Profile != nil && v.Profile.Digest != result.Profile.Digest {
		detail("Verifier", oneParagraph(v.Profile.Model))
	}
	if result.Stats.UsageKnown {
		detail("Tokens", fmt.Sprintf("%d in · %d out", result.Stats.PromptTokens, result.Stats.CompletionTokens))
	}
	if view.Log != "" {
		detail("Log", view.Log)
	}
	if view.ID != "" {
		detail("Reopen", "diffuse review show "+view.ID)
	}
}

func oneParagraph(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func renderFinding(t *term.Term, width int, finding report.Finding) string {
	var text strings.Builder
	label := severityLabel(t, finding.Severity)
	indent := strings.Repeat(" ", 4+term.Cells(label))
	title := wrap(oneParagraph(finding.Title), width, indent)
	text.WriteString("    " + label + t.Bold(strings.TrimPrefix(title, indent)) + "\n")
	location := fmt.Sprintf("%s:%d%s", finding.Path, finding.Line, finding.SideLabel())
	text.WriteString(t.Code(wrap(location, width, "    ")) + "\n")
	text.WriteString(wrap(finding.Body, width, "    ") + "\n\n")
	if finding.Recording != "" {
		dir, _ := home.Dir()
		text.WriteString(wrap("Recording · "+filepath.Join(dir, "videos", finding.Recording), width, "    ") + "\n")
	}
	number := strconv.Itoa(finding.Line)
	evidence := term.Text(strings.Trim(finding.Evidence, " \t"))
	for _, line := range term.Hardwrap(evidence, max(1, width-len(number)-7)) {
		fmt.Fprintf(&text, "    %s %s\n", t.Dim(number+" │"), strings.TrimRight(line, " "))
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
