package github

import (
	"fmt"
	"net/url"
	"regexp"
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
	if rep.Outcome != report.Completed {
		alert := "WARNING"
		if rep.Outcome != report.Partial {
			alert = "CAUTION"
		}
		fmt.Fprintf(&b, "> [!%s]\n> **%s**", alert, view.Assessment)
		if rep.Reason != "" && !strings.EqualFold(rep.Reason, view.Assessment) {
			fmt.Fprintf(&b, " · %s", prose(rep.Reason))
		}
		b.WriteString("\n\n")
	}
	if rep.Summary != "" {
		fmt.Fprintf(&b, "%s\n\n", prose(rep.Summary))
	}
	if rep.Outcome == report.Completed {
		fmt.Fprintf(&b, "**%s**", view.Assessment)
		if view.Issues != "" {
			fmt.Fprintf(&b, " · %s", view.Issues)
		}
		b.WriteString("\n\n")
	} else if view.Issues != "" {
		fmt.Fprintf(&b, "**%s**\n\n", view.Issues)
	}
	writeFindings(&b, view.Findings, rep.Identity, repo)
	if len(rep.Rechecks) > 0 {
		b.WriteString("### Previous findings\n\n")
		for _, c := range rep.Rechecks {
			writeRecheck(&b, c)
		}
		b.WriteString("\n")
	}
	if view.Verification != "" {
		if result.Verification.Failed != "" {
			b.WriteString("Verification incomplete\n\n")
		} else {
			fmt.Fprintf(&b, "Verification · %s\n\n", view.Verification)
		}
	}
	writeCoverage(&b, rep, view)
	return b.String()
}

// priorLocation is the "path:line " a prior finding's text starts with.
var priorLocation = regexp.MustCompile(`^.+?:[0-9]+ (?:\(base\) )?`)

// writeRecheck writes one line for a prior finding: its status, title and current
// location. Only a finding that isn't fixed needs its reason.
func writeRecheck(b *strings.Builder, c report.Recheck) {
	if c.Line == 0 {
		fmt.Fprintf(b, "- **%s** · %s\n", prose(c.Status), prose(c.Previous))
		return
	}
	title := strings.TrimPrefix(c.Previous, report.FixedPrefix)
	if rest := title[len(priorLocation.FindString(title)):]; rest != "" {
		title = rest
	}
	fmt.Fprintf(b, "- **%s** · %s · %s", prose(c.Status), prose(title), code(fmt.Sprintf("%s:%d", c.Path, c.Line)))
	if c.Status != "fixed" {
		fmt.Fprintf(b, " · %s", prose(c.Reason))
	}
	b.WriteString("\n")
}

func writeFindings(b *strings.Builder, findings []report.Finding, id report.ChangeIdentity, repo string) {
	if len(findings) == 0 {
		return
	}
	b.WriteString("### Findings\n\n")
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
	if len(view.Files) > 0 {
		b.WriteString("**Files with findings**\n\n| File | Issues |\n| --- | ---: |\n")
		for _, file := range view.Files {
			fmt.Fprintf(b, "| %s | %d |\n", cell(code(file.Path)), file.Issues)
		}
		b.WriteString("\n")
	}
	for _, item := range view.Withheld {
		fmt.Fprintf(b, "- %s · Withheld (%s)\n", code(item.Path), prose(item.Reason))
	}
	for _, file := range rep.PartialFiles {
		fmt.Fprintf(b, "- %s · Partially reviewed\n", code(file))
	}
	listed := map[string]bool{}
	for _, file := range view.Files {
		listed[file.Path] = true
	}
	for _, file := range rep.ReviewedFiles {
		if listed[file] {
			continue
		}
		fmt.Fprintf(b, "- %s\n", code(file))
	}
	b.WriteString("\n</details>")
}

// FindingURL links a PR finding to the pinned revision on the correct side.
func FindingURL(pull string, id report.ChangeIdentity, f report.Finding) string {
	u, err := url.Parse(pull)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	path := u.EscapedPath()
	i := strings.LastIndex(path, "/pull/")
	if i < 0 {
		return ""
	}
	return blobURL(u.Scheme+"://"+u.Host+path[:i], id, f)
}

func blobURL(repo string, id report.ChangeIdentity, f report.Finding) string {
	sha := id.HeadSHA
	if f.Removed {
		sha = id.BaseSHA
	}
	if repo == "" || !commitSHA.MatchString(sha) {
		return ""
	}
	path := strings.ReplaceAll(url.PathEscape(f.Path), "%2F", "/")
	return fmt.Sprintf("%s/blob/%s/%s#L%d", repo, sha, path, f.Line)
}

func location(repo string, id report.ChangeIdentity, f report.Finding) string {
	label := code(fmt.Sprintf("%s:%d", f.Path, f.Line))
	if repo != "" {
		label = cell(label)
	}
	if link := blobURL(repo, id, f); link != "" {
		label = fmt.Sprintf("[%s](%s)", label, link)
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
