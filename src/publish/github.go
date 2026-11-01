// Package publish owns posting a validated review to a GitHub pull request from a CI
// job over the REST API with the job's own token: one summary comment edited in place,
// each finding inline once (found again by its fingerprint marker on a comment written
// by the publisher's own bot login) and a check run. It must not post unless the
// reviewed commit is still the pull request's head, approve or request changes, write
// model text with mentions, images, media or iframe tags or HTML comments intact, or
// name the product.
package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
)

const (
	maxResponseBytes = 4 << 20
	maxPages         = 100   // of 100 items when listing comments or reviews; more is an error
	maxBodyBytes     = 60000 // GitHub allows 65536 per review or comment body
	maxFindingBytes  = 4000  // of explanation per finding, less when a folded review must fit

	summaryMarker = "<!-- diffuse:summary -->"
)

var (
	findingMarker = regexp.MustCompile(`<!-- diffuse:finding:([a-f0-9]{12}) -->`)
	reviewsMarker = regexp.MustCompile(`<!-- diffuse:reviews:([0-9]+) -->`)
	// remoteTag opens an HTML element GitHub would render with remote content.
	remoteTag = regexp.MustCompile(`(?i)<(img|picture|source|iframe|video|audio)\b`)
)

// DefaultBotLogin is the login GitHub Actions' own token posts as. Only comments by
// the publisher's login carry markers Diffuse trusts.
const DefaultBotLogin = "github-actions[bot]"

var (
	repoName  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	commitSHA = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)
)

// Target identifies the pull request to publish to.
type Target struct {
	API     string
	Repo    string
	Number  int
	HeadSHA string
	Token   string
	// BotLogin is the login the token posts as; markers on any other author's comment
	// are ignored. Empty means DefaultBotLogin.
	BotLogin string
}

// TargetFromEnv reads a GitHub Actions pull_request job: GITHUB_REPOSITORY,
// GITHUB_TOKEN, GITHUB_API_URL and the event payload at GITHUB_EVENT_PATH. The
// pull request number and head may instead come from DIFFUSE_GITHUB_PR and
// DIFFUSE_GITHUB_SHA for other CI systems, and DIFFUSE_BOT_LOGIN names the login a
// token other than the Actions token posts as, such as an App's <slug>[bot].
func TargetFromEnv(getenv func(string) string, readFile func(string) ([]byte, error)) (Target, error) {
	t := Target{API: getenv("GITHUB_API_URL"), Repo: getenv("GITHUB_REPOSITORY"), Token: getenv("GITHUB_TOKEN"), HeadSHA: getenv("DIFFUSE_GITHUB_SHA"), BotLogin: getenv("DIFFUSE_BOT_LOGIN")}
	if t.API == "" {
		t.API = "https://api.github.com"
	}
	if event := getenv("GITHUB_EVENT_PATH"); event != "" && getenv("DIFFUSE_GITHUB_PR") == "" {
		data, err := readFile(event)
		if err != nil {
			return Target{}, fmt.Errorf("cannot read the event payload: %w", err)
		}
		var payload struct {
			PullRequest struct {
				Number int `json:"number"`
				Head   struct {
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
		}
		if json.Unmarshal(data, &payload) != nil || payload.PullRequest.Number == 0 {
			return Target{}, errors.New("this job is not a pull_request event; set DIFFUSE_GITHUB_PR and DIFFUSE_GITHUB_SHA")
		}
		t.Number, t.HeadSHA = payload.PullRequest.Number, payload.PullRequest.Head.SHA
	} else if _, err := fmt.Sscanf(getenv("DIFFUSE_GITHUB_PR"), "%d", &t.Number); err != nil {
		return Target{}, errors.New("no pull request context: run in a pull_request workflow or set DIFFUSE_GITHUB_PR and DIFFUSE_GITHUB_SHA")
	}
	switch {
	case t.Token == "":
		return Target{}, errors.New("GITHUB_TOKEN is not set")
	case !validRepo(t.Repo):
		return Target{}, errors.New("GITHUB_REPOSITORY must be owner/name")
	case t.Number < 1:
		return Target{}, errors.New("invalid pull request number")
	case !commitSHA.MatchString(t.HeadSHA):
		return Target{}, errors.New("the pull request head commit is missing or invalid")
	}
	u, err := url.Parse(t.API)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname()))) {
		return Target{}, errors.New("GITHUB_API_URL must be https (or literal loopback http)")
	}
	t.API = strings.TrimSuffix(t.API, "/")
	return t, nil
}

// validRepo accepts owner/name and rejects dot segments that would alter the API path.
func validRepo(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return repoName.MatchString(repo) && owner != "." && owner != ".." && name != "." && name != ".."
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Published reports what Publish did.
type Published struct {
	Inline   int  // findings posted as new inline comments
	InBody   int  // new findings folded into the review body
	Repeated int  // findings already on the pull request, not posted again
	Summary  bool // the summary comment was created or edited
	CheckRun bool
}

// Publish posts result to the pull request: a review with an inline comment for each
// finding not already there, the summary comment created or edited in place, and a
// check run. The reviewed commit must be the pull request head, both as the job saw it
// and as GitHub reports it now, so a push during the review publishes nothing. A
// cancelled review posts only the check, since nothing was concluded about the commit.
func Publish(ctx context.Context, t Target, id string, result engine.ReviewResult) (Published, error) {
	report := result.Report
	if report.Identity.HeadSHA != t.HeadSHA {
		return Published{}, fmt.Errorf("reviewed commit %.12s is not the pull request head %.12s; check out the head commit before reviewing", report.Identity.HeadSHA, t.HeadSHA)
	}
	if report.Outcome != engine.Completed && report.Outcome != engine.Partial && report.Outcome != engine.Failed && report.Outcome != engine.Cancelled {
		return Published{}, errors.New("unknown review outcome")
	}
	if t.BotLogin == "" {
		t.BotLogin = DefaultBotLogin
	}
	c := &client{target: t, http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	current, err := c.currentHead(ctx)
	if err != nil {
		return Published{}, err
	}
	if current != report.Identity.HeadSHA {
		return Published{}, fmt.Errorf("reviewed commit %.12s is not the pull request head %.12s; the pull request moved on, review its new head commit", report.Identity.HeadSHA, current)
	}
	published := Published{}
	view := engine.NewView(result)
	if report.Outcome != engine.Cancelled {
		posted, err := c.postedFindings(ctx)
		if err != nil {
			return Published{}, err
		}
		var fresh []engine.Finding
		for _, finding := range view.Findings {
			if print := engine.Fingerprint(finding); posted[print] {
				published.Repeated++
			} else {
				posted[print] = true
				fresh = append(fresh, finding)
			}
		}
		if len(fresh) > 0 {
			body, comments := renderReview(fresh, false)
			status, err := c.post(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews", t.Repo, t.Number), map[string]any{"commit_id": t.HeadSHA, "event": "COMMENT", "body": body, "comments": comments})
			if status == http.StatusUnprocessableEntity {
				// A line outside the pull request diff rejects the whole review; keep every
				// finding visible by moving them into the body instead.
				body, _ = renderReview(fresh, true)
				status, err = c.post(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews", t.Repo, t.Number), map[string]any{"commit_id": t.HeadSHA, "event": "COMMENT", "body": body})
				published.InBody = len(fresh)
			} else {
				published.Inline = len(fresh)
			}
			if err != nil {
				return Published{}, err
			}
		}
		if err := c.publishSummary(ctx, result, view); err != nil {
			return published, err
		}
		published.Summary = true
	}
	title, summary, conclusion := checkOutput(result, view)
	if status, err := c.post(ctx, fmt.Sprintf("/repos/%s/check-runs", t.Repo), map[string]any{"name": "diffuse", "head_sha": t.HeadSHA, "status": "completed", "conclusion": conclusion, "output": map[string]string{"title": title, "summary": summary}}); err == nil {
		published.CheckRun = true
	} else if status != http.StatusForbidden && status != http.StatusNotFound {
		return published, err
	}
	return published, nil
}

type client struct {
	target Target
	http   *http.Client
}

func (c *client) do(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.target.API+path, reader)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.target.Token)
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return 0, nil, errors.New("GitHub request failed")
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return response.StatusCode, nil, errors.New("GitHub response could not be read")
	}
	return response.StatusCode, data, nil
}

// post sends a JSON body and returns the status; any non-2xx status is also an error.
func (c *client) post(ctx context.Context, path string, body any) (int, error) {
	return c.send(ctx, http.MethodPost, path, body)
}

func (c *client) send(ctx context.Context, method, path string, body any) (int, error) {
	status, _, err := c.do(ctx, method, path, body)
	if err != nil {
		return status, err
	}
	if status < 200 || status > 299 {
		return status, fmt.Errorf("GitHub returned HTTP %d", status)
	}
	return status, nil
}

// item is what matters about a listed comment or review: who wrote it and its text.
// Only the publisher's own bot login counts for Diffuse's own markers, so neither a
// person nor another bot can suppress a finding or hijack the summary by planting one.
type item struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User struct {
		Type  string `json:"type"`
		Login string `json:"login"`
	} `json:"user"`
}

// own reports whether the publisher's own bot wrote it.
func (c *client) own(it item) bool {
	return it.User.Type == "Bot" && it.User.Login == c.target.BotLogin
}

// currentHead asks GitHub for the pull request's head commit as it is now.
func (c *client) currentHead(ctx context.Context) (string, error) {
	status, data, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", c.target.Repo, c.target.Number), nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("GitHub returned HTTP %d reading the pull request", status)
	}
	var pull struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if json.Unmarshal(data, &pull) != nil || !commitSHA.MatchString(pull.Head.SHA) {
		return "", errors.New("GitHub returned an unreadable pull request")
	}
	return pull.Head.SHA, nil
}

// list pages through a comment or review listing until a short page, so no marker is
// missed. A listing longer than maxPages pages is an error rather than a partial
// answer: deduplicating against part of it would post findings again.
func (c *client) list(ctx context.Context, path string) ([]item, error) {
	kind := path[strings.LastIndex(path, "/")+1:]
	var all []item
	for page := 1; ; page++ {
		if page > maxPages {
			return nil, fmt.Errorf("the pull request has more than %d %s; not publishing", maxPages*100, kind)
		}
		status, data, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=100&page=%d", path, page), nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("GitHub returned HTTP %d listing %s", status, kind)
		}
		var items []item
		if json.Unmarshal(data, &items) != nil {
			return nil, errors.New("GitHub returned an unreadable list")
		}
		all = append(all, items...)
		if len(items) < 100 {
			return all, nil
		}
	}
}

// postedFindings collects the fingerprints of findings already on the pull request,
// from the bot's own inline review comments and review bodies (the fallback form).
func (c *client) postedFindings(ctx context.Context) (map[string]bool, error) {
	posted := map[string]bool{}
	for _, path := range []string{fmt.Sprintf("/repos/%s/pulls/%d/comments", c.target.Repo, c.target.Number), fmt.Sprintf("/repos/%s/pulls/%d/reviews", c.target.Repo, c.target.Number)} {
		items, err := c.list(ctx, path)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if !c.own(it) {
				continue
			}
			for _, match := range findingMarker.FindAllStringSubmatch(it.Body, -1) {
				posted[match[1]] = true
			}
		}
	}
	return posted, nil
}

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

type comment struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
	Body string `json:"body"`
}

// renderReview builds the review that carries new findings: a one-line body and an
// inline comment per finding, or, when inBody is set, the findings folded into the
// body for the fallback path. Each finding ends with its hidden fingerprint marker.
func renderReview(findings []engine.Finding, inBody bool) (string, []comment) {
	if inBody {
		return foldFindings(findings), nil
	}
	var comments []comment
	for _, finding := range findings {
		comments = append(comments, comment{Path: finding.Path, Line: finding.Line, Side: "RIGHT", Body: renderFinding(finding, maxFindingBytes)})
	}
	return count(len(findings), "new issue") + ".", comments
}

// foldFindings is the fallback review body with every finding in it. When the body
// would pass GitHub's limit it shortens each finding's explanation evenly, never a
// title, location or marker, so every fingerprint survives and a later run still sees
// the finding as posted. Only a run with well over a hundred new findings cannot fit
// even then; GitHub then rejects the body and publication fails openly.
func foldFindings(findings []engine.Finding) string {
	fold := func(limit int) string {
		var body strings.Builder
		body.WriteString(count(len(findings), "new issue") + ".")
		for _, finding := range findings {
			fmt.Fprintf(&body, "\n\n---\n`%s:%d`\n\n%s", safe(finding.Path, 300), finding.Line, renderFinding(finding, limit))
		}
		return body.String()
	}
	body := fold(maxFindingBytes)
	if len(body) <= maxBodyBytes {
		return body
	}
	// Share what the fixed parts leave evenly, then back off for the bytes that
	// neutralizing the text adds.
	limit := max((maxBodyBytes-len(fold(0)))/len(findings), 0)
	for body = fold(limit); len(body) > maxBodyBytes && limit > 0; body = fold(limit) {
		limit = limit * 3 / 4
	}
	return body
}

// renderFinding is one inline comment: the severity label and title, the body cut at
// bodyLimit bytes, then the hidden fingerprint marker that a later run looks for.
func renderFinding(finding engine.Finding, bodyLimit int) string {
	title := safe(firstLine(finding.Title), 200)
	if finding.Severity != "" {
		title = severityLabel(finding.Severity) + " · " + title
	} else {
		title = "**" + title + "**"
	}
	return fmt.Sprintf("%s\n\n%s\n\n<!-- diffuse:finding:%s -->", title, safe(finding.Body, bodyLimit), engine.Fingerprint(finding))
}

// severityLabel is the Markdown badge for a severity: text and an emoji, never an image.
func severityLabel(severity engine.Severity) string {
	return map[engine.Severity]string{engine.P0: "🔴 **P0**", engine.P1: "🟠 **P1**", engine.P2: "🟡 **P2**"}[severity]
}

// renderSummary builds the summary comment: a verdict with counts by severity that
// follows the report's outcome (a partial review says so and gives its reason), what
// the change does when the reviewer said, a findings table, a collapsed coverage
// section naming withheld files, and the review count.
func renderSummary(result engine.ReviewResult, view engine.View, reviews int) string {
	report := result.Report
	var body strings.Builder
	coverage := count(view.Reviewed, "file")
	if view.Changed > 0 {
		coverage = fmt.Sprintf("%d of %s", view.Reviewed, count(view.Changed, "file"))
	}
	verdict := "No issues found"
	if n := len(view.Findings); n > 0 {
		verdict = count(n, "issue") + " found"
	}
	if report.Outcome == engine.Partial {
		verdict = "Partial review · " + strings.ToLower(verdict[:1]) + verdict[1:]
	}
	switch {
	case report.Outcome == engine.Failed:
		body.WriteString("**This review could not be completed.** " + safe(report.Reason, 1000))
	case len(view.Findings) == 0:
		fmt.Fprintf(&body, "**%s** in %s. This is not proof the change is correct.", verdict, coverage)
	default:
		fmt.Fprintf(&body, "**%s** in %s", verdict, coverage)
		for _, severity := range []engine.Severity{engine.P0, engine.P1, engine.P2} {
			if n := view.Count(severity); n > 0 {
				// "🔴 P0" with the count between the dot and the badge: "🔴 1 P0".
				body.WriteString(" · " + strings.Replace(strings.ReplaceAll(severityLabel(severity), "**", ""), " ", fmt.Sprintf(" %d ", n), 1))
			}
		}
	}
	if report.Outcome == engine.Partial && report.Reason != "" {
		body.WriteString("\n\n" + safe(report.Reason, 1000))
	}
	if report.Summary != "" {
		body.WriteString("\n\n**What this PR does**\n\n" + safe(report.Summary, engine.MaxSummary))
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
	if report.Outcome != engine.Failed {
		fmt.Fprintf(&body, "\n\n<details>\n<summary>%s reviewed", coverage)
		if len(view.Withheld) > 0 {
			fmt.Fprintf(&body, ", %s withheld", count(len(view.Withheld), "file"))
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
	fmt.Fprintf(&body, "\n\nReviews %d · last reviewed %.8s", reviews, report.Identity.HeadSHA)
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

// checkOutput maps the result to a check: success only for a completed review with no
// findings, failure only when the review failed, neutral otherwise, so the check
// informs without blocking merges. The title carries the counts in one line and says
// when the review is partial; the summary then gives the reason.
func checkOutput(result engine.ReviewResult, view engine.View) (title, summary, conclusion string) {
	report := result.Report
	coverage := count(view.Reviewed, "file")
	if view.Changed > 0 {
		coverage = fmt.Sprintf("%d of %s", view.Reviewed, count(view.Changed, "file"))
	}
	switch report.Outcome {
	case engine.Failed:
		return "Review failed", safe("The review could not be completed: "+report.Reason, 1000), "failure"
	case engine.Cancelled:
		// GitHub's own value for a run stopped before it concluded. `neutral` would say
		// the review ran and took no position; a cancelled one took none because it
		// never finished, and the check should read that way.
		return "Cancelled", "The review was cancelled.", "cancelled"
	}
	conclusion = "neutral"
	if len(view.Findings) == 0 {
		title = "No issues"
		summary = fmt.Sprintf("No issues found in %s. This is not proof the change is correct.", coverage)
		if report.Outcome == engine.Completed {
			conclusion = "success"
		}
	} else {
		var rated []string
		for _, severity := range []engine.Severity{engine.P0, engine.P1, engine.P2} {
			if n := view.Count(severity); n > 0 {
				rated = append(rated, fmt.Sprintf("%d %s", n, severity))
			}
		}
		title = count(len(view.Findings), "issue")
		if len(rated) > 0 {
			title += " (" + strings.Join(rated, ", ") + ")"
		}
		summary = fmt.Sprintf("%s found in %s; see the review comments.", count(len(view.Findings), "issue"), coverage)
	}
	title += " · " + coverage + " reviewed"
	if report.Outcome == engine.Partial {
		title = "Partial review · " + title
		summary = safe("This review is partial: "+report.Reason, 1000) + "\n\n" + summary
	}
	return title, summary, conclusion
}
