package github

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// Markdown renders a standalone review without GitHub markers or repository links.
func Markdown(result engine.ReviewResult, includeUnconfirmed bool) string {
	body := markdown(result, engine.NewView(result), "")
	v := result.Verification
	if !includeUnconfirmed || v == nil || len(v.Unconfirmed) == 0 {
		return body
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n### Unconfirmed findings (%d)\n\n", body, len(v.Unconfirmed))
	if v.Summary != "" {
		fmt.Fprintf(&b, "%s\n\n", prose(v.Summary))
	}
	writeStandalone(&b, v.Unconfirmed, result.Report.Identity)
	return strings.TrimSpace(b.String())
}

func markdown(result engine.ReviewResult, view engine.View, repo string) string {
	rep := result.Report
	var b strings.Builder
	title := prose(rep.Title)
	if title == "" {
		title = "Code review"
	}
	fmt.Fprintf(&b, "## %s\n\n", title)
	if rep.Summary != "" {
		fmt.Fprintf(&b, "%s\n\n", prose(rep.Summary))
	}
	switch rep.Outcome {
	case report.Partial:
		fmt.Fprintf(&b, "> [!WARNING]\n> **Partial review** · %s\n\n", prose(rep.Reason))
	case report.Failed, report.Cancelled:
		fmt.Fprintf(&b, "> [!CAUTION]\n> **Review %s** · %s\n\n", rep.Outcome, prose(rep.Reason))
	case report.Completed:
		if rep.IssueCount() == 0 {
			b.WriteString("**No findings recorded**\n\n")
		}
	}
	writeFindings(&b, view.Findings, rep.Identity, repo)
	if len(rep.Rechecks) > 0 {
		b.WriteString("### Previous findings\n\n")
		for _, c := range rep.Rechecks {
			fmt.Fprintf(&b, "- **%s** · %s", prose(c.Status), prose(c.Previous))
			if c.Line > 0 {
				fmt.Fprintf(&b, " · %s · %s", code(fmt.Sprintf("%s:%d", c.Path, c.Line)), prose(c.Reason))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	writeCoverage(&b, rep, view)
	return b.String()
}

func writeFindings(b *strings.Builder, findings []report.Finding, id report.ChangeIdentity, repo string) {
	if len(findings) == 0 {
		return
	}
	fmt.Fprintf(b, "### Findings (%d)\n\n", len(findings))
	if repo == "" {
		writeStandalone(b, findings, id)
		return
	}
	b.WriteString("| Priority | Finding | Location |\n| --- | --- | --- |\n")
	for _, f := range findings {
		priority := severityLabel(f.Severity)
		if priority == "" {
			priority = "—"
		}
		fmt.Fprintf(b, "| %s | %s | %s |\n", priority, cell(prose(f.Title)), location(repo, id, f))
	}
	b.WriteString("\n")
}

func writeStandalone(b *strings.Builder, findings []report.Finding, id report.ChangeIdentity) {
	for _, f := range findings {
		fmt.Fprintf(b, "%s · %s\n\n%s\n\n", findingTitle(f), location("", id, f), prose(f.Body)+recordingLink(f))
	}
}

func writeCoverage(b *strings.Builder, rep report.Report, view engine.View) {
	if view.Partial+view.Reviewed+len(view.Withheld) == 0 {
		fmt.Fprintf(b, "Coverage · %s reviewed", view.Coverage())
		return
	}
	fmt.Fprintf(b, "<details>\n<summary>Coverage · %s reviewed", view.Coverage())
	if n := len(view.Withheld); n > 0 {
		fmt.Fprintf(b, " · %d withheld", n)
	}
	b.WriteString("</summary>\n\n")
	for _, item := range view.Withheld {
		fmt.Fprintf(b, "- %s · Withheld (%s)\n", code(item.Path), prose(item.Reason))
	}
	for _, file := range rep.PartialFiles {
		fmt.Fprintf(b, "- %s · Partially reviewed\n", code(file))
	}
	for _, file := range rep.ReviewedFiles {
		fmt.Fprintf(b, "- %s\n", code(file))
	}
	b.WriteString("\n</details>")
}

func location(repo string, id report.ChangeIdentity, f report.Finding) string {
	sha := id.HeadSHA
	if f.Removed {
		sha = id.BaseSHA
	}
	label := code(fmt.Sprintf("%s:%d", f.Path, f.Line))
	if repo != "" {
		label = cell(label)
	}
	if repo != "" && commitSHA.MatchString(sha) {
		path := strings.ReplaceAll(url.PathEscape(f.Path), "%2F", "/")
		label = fmt.Sprintf("[%s](%s/blob/%s/%s#L%d)", label, repo, sha, path, f.Line)
	}
	return label + f.SideLabel()
}

var escapeProse = strings.NewReplacer(`\`, `\\`, "<", "&lt;", "[", `\[`, "]", `\]`)

// prose keeps each paragraph on one line and preserves inline code.
func prose(text string) string {
	text = visible(strings.Join(strings.Fields(text), " "))
	parts := strings.Split(safe(text, len(text)), "`")
	for i := range parts {
		if i%2 == 0 || i == len(parts)-1 {
			parts[i] = escapeProse.Replace(parts[i])
		}
	}
	return strings.Join(parts, "`")
}

func visible(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, text)
}

func code(text string) string {
	text = visible(text)
	text = safe(text, len(text))
	if n := strings.Count(text, "`"); n > 0 {
		fence := strings.Repeat("`", n+1)
		return fence + " " + text + " " + fence
	}
	return "`" + text + "`"
}
