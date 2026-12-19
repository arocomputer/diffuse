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
	reviews := 0
	if newest != nil {
		if match := reviewsMarker.FindStringSubmatch(newest.Body); match != nil {
			reviews, _ = strconv.Atoi(match[1])
		}
		if c.target.RepositoryID != 0 && newest.Body == renderSummary(result, view, repo, reviews) {
			return nil
		}
		status, err := c.send(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/issues/comments/%d", c.target.Repo, newest.ID), map[string]any{"body": renderSummary(result, view, repo, reviews+1)})
		if status != http.StatusForbidden && status != http.StatusNotFound {
			return err
		}
	}
	_, err = c.post(ctx, fmt.Sprintf("/repos/%s/issues/%d/comments", c.target.Repo, c.target.Number), map[string]any{"body": renderSummary(result, view, repo, reviews+1)})
	return err
}

// PullRequestURL links only a review of the exact PR head.
func (t Target) PullRequestURL(head string) string {
	if t.Number < 1 || head != t.HeadSHA || !commitSHA.MatchString(head) {
		return ""
	}
	return fmt.Sprintf("%s/pull/%d", t.repositoryURL(), t.Number)
}

// Enterprise Server serves the REST API and web UI on the same host.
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

func cell(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "|", "\\|"), "\n", " ")
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// safe neutralizes mentions, embedded media and forged markers in untrusted Markdown.
func safe(text string, limit int) string {
	if len(text) > limit {
		text = text[:limit] + "…"
	}
	text = strings.ReplaceAll(text, "@", "@\u200b")
	text = strings.ReplaceAll(text, "![", "!\u200b[")
	text = strings.ReplaceAll(text, "<!--", "<\u200b!--")
	text = remoteTag.ReplaceAllString(text, "<\u200b$1")
	return strings.ToValidUTF8(text, "�")
}

// SummaryText extracts display text from a published summary. It is never
// trusted as a saved report or supplied to a reviewer.
func SummaryText(body string) (string, string, bool) {
	text, _, ok := strings.Cut(body, summaryMarker)
	if !ok || !reviewsMarker.MatchString(body) || !strings.HasPrefix(text, "## ") {
		return "", "", false
	}
	title, rest, _ := strings.Cut(text[3:], "\n")
	title, rest = strings.TrimSpace(title), strings.TrimSpace(rest)
	return title, rest, title != "" && rest != ""
}
