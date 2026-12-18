// The pull request's one summary comment, created or edited in place, and the Markdown
// helpers every body shares.

package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/engine"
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
	repo := c.target.repositoryURL()
	if newest != nil {
		reviews := 0
		if match := reviewsMarker.FindStringSubmatch(newest.Body); match != nil {
			reviews, _ = strconv.Atoi(match[1])
		}
		status, err := c.send(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/issues/comments/%d", c.target.Repo, newest.ID), map[string]any{"body": renderSummary(result, view, repo, reviews+1)})
		if err == nil || status < 400 {
			return err
		}
	}
	_, err = c.post(ctx, fmt.Sprintf("/repos/%s/issues/%d/comments", c.target.Repo, c.target.Number), map[string]any{"body": renderSummary(result, view, repo, 1)})
	return err
}

// repositoryURL maps the configured REST endpoint to its GitHub web origin.
// Enterprise Server serves its REST API under /api/v3 on the same host.
func (t Target) repositoryURL() string {
	endpoint, err := url.Parse(t.API)
	if err != nil || endpoint.Host == "" {
		return ""
	}
	if endpoint.Host == "api.github.com" {
		return "https://github.com/" + t.Repo
	}
	return endpoint.Scheme + "://" + endpoint.Host + "/" + t.Repo
}

// renderSummary adds publication metadata outside the reusable Markdown body.
func renderSummary(result engine.ReviewResult, view engine.View, repo string, reviews int) string {
	body := markdown(result, view, repo)
	footer := fmt.Sprintf("<sub>Review %d · `%.8s`</sub>\n\n%s<!-- diffuse:reviews:%d -->", reviews, result.Report.Identity.HeadSHA, summaryMarker, reviews)
	return truncate(body, footer)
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
