// The pull request's one summary comment, created or edited in place, and the Markdown
// helpers every body shares.

package github

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// publishSummary creates the pull request's one summary comment or edits it in place,
// carrying the count of reviews published so far forward. The newest trusted summary
// (last in list order) is the one edited. A summary GitHub refuses to edit (another
// identity wrote it under the same login, or the token lost the right) is left alone
// and a new one is created, so the run still publishes; being newer, that successor
// is the one every later run edits, so the old one is not retried and multiplied.
func (c *client) publishSummary(ctx context.Context, result engine.ReviewResult, view engine.View) error {
	comments, err := c.list(ctx, fmt.Sprintf("/repos/%s/issues/%d/comments", c.target.Repo, c.target.Number))
	if err != nil {
		return err
	}
	var newest *item
	for i := range comments {
		if c.own(comments[i]) && strings.Contains(comments[i].Body, summaryMarker) {
			newest = &comments[i]
		}
	}
	if newest != nil {
		reviews := 0
		if match := reviewsMarker.FindStringSubmatch(newest.Body); match != nil {
			reviews, _ = strconv.Atoi(match[1])
		}
		status, err := c.send(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/issues/comments/%d", c.target.Repo, newest.ID), map[string]any{"body": renderSummary(result, view, reviews+1)})
		if err == nil || status < 400 {
			return err
		}
	}
	_, err = c.post(ctx, fmt.Sprintf("/repos/%s/issues/%d/comments", c.target.Repo, c.target.Number), map[string]any{"body": renderSummary(result, view, 1)})
	return err
}

// renderSummary builds the summary comment: a verdict with counts by severity that
// follows the report's outcome (a partial review says so and gives its reason), what
// the change does when the reviewer said, a findings table, a collapsed coverage
// section naming withheld files and saying how the verification pass went when there
// was one, and the review count.
func renderSummary(result engine.ReviewResult, view engine.View, reviews int) string {
	rep := result.Report
	var body strings.Builder
	coverage := count(view.Reviewed, "file")
	if view.Changed > 0 {
		coverage = fmt.Sprintf("%d of %s", view.Reviewed, count(view.Changed, "file"))
	}
	verdict := "No issues found"
	if n := len(view.Findings); n > 0 {
		verdict = count(n, "issue") + " found"
	}
	if rep.Outcome == report.Partial {
		verdict = "Partial review · " + strings.ToLower(verdict[:1]) + verdict[1:]
	}
	switch {
	case rep.Outcome == report.Failed:
		body.WriteString("**This review could not be completed.** " + safe(rep.Reason, 1000))
	case len(view.Findings) == 0:
		fmt.Fprintf(&body, "**%s** in %s. This is not proof the change is correct.", verdict, coverage)
	default:
		fmt.Fprintf(&body, "**%s** in %s", verdict, coverage)
		for _, severity := range []report.Severity{report.P0, report.P1, report.P2} {
			if n := view.Count(severity); n > 0 {
				// "🔴 P0" with the count between the dot and the badge: "🔴 1 P0".
				body.WriteString(" · " + strings.Replace(strings.ReplaceAll(severityLabel(severity), "**", ""), " ", fmt.Sprintf(" %d ", n), 1))
			}
		}
	}
	if rep.Outcome == report.Partial && rep.Reason != "" {
		body.WriteString("\n\n" + safe(rep.Reason, 1000))
	}
	if rep.Summary != "" {
		body.WriteString("\n\n**What this PR does**\n\n" + safe(rep.Summary, report.MaxSummary))
	}
	if len(view.Findings) > 0 {
		rated := view.Count("") < len(view.Findings)
		if rated {
			body.WriteString("\n\n| Severity | Location | Issue |\n| --- | --- | --- |")
		} else {
			body.WriteString("\n\n| Location | Issue |\n| --- | --- |")
		}
		for _, finding := range view.Findings {
			row := fmt.Sprintf("| `%s:%d` | %s |", cell(safe(finding.Path, 300)), finding.Line, cell(safe(firstLine(finding.Title), 200)))
			if rated {
				row = "| " + strings.ReplaceAll(severityLabel(finding.Severity), "**", "") + " " + row
			}
			body.WriteString("\n" + row)
		}
	}
	if rep.Outcome != report.Failed {
		fmt.Fprintf(&body, "\n\n<details>\n<summary>%s reviewed", coverage)
		if len(view.Withheld) > 0 {
			fmt.Fprintf(&body, ", %s withheld", count(len(view.Withheld), "file"))
		}
		if view.Verification != "" {
			body.WriteString(", " + cell(safe(view.Verification, 300)))
		}
		body.WriteString("</summary>\n")
		if len(view.Withheld) == 0 {
			body.WriteString("\nNo changed file was withheld from the reviewer.\n")
		}
		for _, withheld := range view.Withheld {
			fmt.Fprintf(&body, "\n- `%s` (%s)", cell(safe(withheld.Path, 300)), safe(withheld.Reason, 200))
		}
		if len(view.Withheld) > 0 {
			body.WriteString("\n")
		}
		body.WriteString("\n</details>")
	}
	fmt.Fprintf(&body, "\n\nReviews %d · last reviewed %.8s", reviews, rep.Identity.HeadSHA)
	marker := fmt.Sprintf("%s<!-- diffuse:reviews:%d -->", summaryMarker, reviews)
	return truncate(body.String(), marker)
}

// truncate bounds a body to GitHub's limit, keeping the trailing marker intact.
func truncate(body, marker string) string {
	if marker != "" {
		marker = "\n\n" + marker
	}
	if len(body)+len(marker) > maxBodyBytes {
		body = strings.ToValidUTF8(body[:maxBodyBytes-len(marker)-16], "") + "\n\n[truncated]"
	}
	return body + marker
}

// cell makes text safe inside a Markdown table cell.
func cell(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "|", "\\|"), "\n", " ")
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// count is "1 issue", "2 issues", "3 new issues".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// safe makes model-written text harmless in GitHub Markdown: no mentions, no remote
// images or media (Markdown or raw HTML tags, in any case), no HTML comments (which
// could forge a marker).
func safe(text string, limit int) string {
	if len(text) > limit {
		text = text[:limit] + "…"
	}
	text = strings.ReplaceAll(text, "@", "@​")
	text = strings.ReplaceAll(text, "![", "!​[")
	text = strings.ReplaceAll(text, "<!--", "<​!--")
	text = remoteTag.ReplaceAllString(text, "<​$1")
	return strings.ToValidUTF8(text, "�")
}
