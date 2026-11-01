// Package github publishes a validated review to a pull request from a CI job.
// It speaks the REST API with the job's own token, so a self-hosted setup needs no
// server, webhook or app: the workflow runs the review where the code already is.
//
// Publication is deliberately narrow. It refuses to post unless the reviewed commit
// is the pull request's current head, never approves or requests changes, writes
// model text with mentions, images and HTML comments neutralized, and is idempotent
// per review ID so a re-run of the same job does not post twice.
package github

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
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
)

const (
	maxResponseBytes = 4 << 20
	maxReviewPages   = 5
	maxBodyBytes     = 60000 // GitHub allows 65536 per review or comment body
)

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
}

// TargetFromEnv reads a GitHub Actions pull_request job: GITHUB_REPOSITORY,
// GITHUB_TOKEN, GITHUB_API_URL and the event payload at GITHUB_EVENT_PATH. The
// pull request number and head may instead come from DIFFUSE_GITHUB_PR and
// DIFFUSE_GITHUB_SHA for other CI systems.
func TargetFromEnv(getenv func(string) string, readFile func(string) ([]byte, error)) (Target, error) {
	t := Target{API: getenv("GITHUB_API_URL"), Repo: getenv("GITHUB_REPOSITORY"), Token: getenv("GITHUB_TOKEN"), HeadSHA: getenv("DIFFUSE_GITHUB_SHA")}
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
	Skipped  bool // a review for this ID already exists
	Inline   int  // findings posted as inline comments
	InBody   int  // findings folded into the review body
	CheckRun bool
}

// Publish posts one review and one check run for result, unless this review ID was
// already posted. The reviewed commit must be the pull request head.
func Publish(ctx context.Context, t Target, id string, result engine.ReviewResult) (Published, error) {
	report := result.Report
	if report.Identity.HeadSHA != t.HeadSHA {
		return Published{}, fmt.Errorf("reviewed commit %.12s is not the pull request head %.12s; check out the head commit before reviewing", report.Identity.HeadSHA, t.HeadSHA)
	}
	if report.Outcome != core.Completed && report.Outcome != core.Partial && report.Outcome != core.Failed && report.Outcome != core.Cancelled {
		return Published{}, errors.New("unknown review outcome")
	}
	c := &client{target: t, http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	marker := "<!-- diffuse:" + id + " -->"
	if exists, err := c.hasReview(ctx, marker); err != nil {
		return Published{}, err
	} else if exists {
		return Published{Skipped: true}, nil
	}
	published := Published{}
	// A cancelled run is not published: nothing was concluded about this commit.
	if report.Outcome != core.Cancelled {
		body, comments := render(marker, result)
		status, err := c.post(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews", t.Repo, t.Number), map[string]any{"commit_id": t.HeadSHA, "event": "COMMENT", "body": body, "comments": comments})
		if status == http.StatusUnprocessableEntity && len(comments) > 0 {
			// A line outside the pull request diff rejects the whole review; keep every
			// finding visible by moving them into the body instead.
			body, _ = renderWith(marker, result, true)
			status, err = c.post(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews", t.Repo, t.Number), map[string]any{"commit_id": t.HeadSHA, "event": "COMMENT", "body": body})
			published.InBody = len(report.Findings)
		} else {
			published.Inline = len(comments)
			published.InBody = len(report.Findings) - len(comments)
		}
		if err != nil {
			return Published{}, err
		}
	}
	title, summary, conclusion := checkOutput(result)
	if status, err := c.post(ctx, fmt.Sprintf("/repos/%s/check-runs", t.Repo), map[string]any{"name": "Diffuse", "head_sha": t.HeadSHA, "status": "completed", "conclusion": conclusion, "output": map[string]string{"title": title, "summary": summary}}); err == nil {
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
	status, _, err := c.do(ctx, http.MethodPost, path, body)
	if err != nil {
		return status, err
	}
	if status < 200 || status > 299 {
		return status, fmt.Errorf("GitHub returned HTTP %d", status)
	}
	return status, nil
}

func (c *client) hasReview(ctx context.Context, marker string) (bool, error) {
	for page := 1; page <= maxReviewPages; page++ {
		status, data, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d/reviews?per_page=100&page=%d", c.target.Repo, c.target.Number, page), nil)
		if err != nil {
			return false, err
		}
		if status != http.StatusOK {
			return false, fmt.Errorf("GitHub returned HTTP %d listing reviews", status)
		}
		var reviews []struct {
			Body string `json:"body"`
		}
		if json.Unmarshal(data, &reviews) != nil {
			return false, errors.New("GitHub returned an unreadable review list")
		}
		for _, review := range reviews {
			if strings.Contains(review.Body, marker) {
				return true, nil
			}
		}
		if len(reviews) < 100 {
			return false, nil
		}
	}
	return false, nil
}

type comment struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
	Body string `json:"body"`
}

func render(marker string, result engine.ReviewResult) (string, []comment) {
	return renderWith(marker, result, false)
}

// renderWith builds the review body and inline comments; inBody folds findings into
// the body for the fallback path.
func renderWith(marker string, result engine.ReviewResult, inBody bool) (string, []comment) {
	report := result.Report
	var body strings.Builder
	switch {
	case report.Outcome == core.Failed:
		body.WriteString("**Diffuse could not complete this review.**")
	case report.Outcome == core.Partial:
		fmt.Fprintf(&body, "**Diffuse reviewed part of this change** and found %d issue(s).", len(report.Findings))
	case len(report.Findings) == 0:
		body.WriteString("**Diffuse found no issues.** This is not proof the change is correct.")
	default:
		fmt.Fprintf(&body, "**Diffuse found %d issue(s).**", len(report.Findings))
	}
	if report.Reason != "" {
		fmt.Fprintf(&body, "\n\n%s", safe(report.Reason, 1000))
	}
	var comments []comment
	for _, finding := range report.Findings {
		text := fmt.Sprintf("**%s**\n\n%s", safe(finding.Title, 200), safe(finding.Body, 4000))
		if inBody {
			fmt.Fprintf(&body, "\n\n---\n`%s:%d`\n%s", safe(finding.Path, 300), finding.Line, text)
		} else {
			comments = append(comments, comment{Path: finding.Path, Line: finding.Line, Side: "RIGHT", Body: text})
		}
	}
	body.WriteString("\n\n" + marker)
	out := body.String()
	if len(out) > maxBodyBytes {
		out = out[:maxBodyBytes-len(marker)-16] + "\n\n[truncated]\n\n" + marker
	}
	return out, comments
}

// safe makes model-written text harmless in GitHub Markdown: no mentions, no
// remote images, no HTML comments (which could forge the idempotency marker).
func safe(text string, limit int) string {
	if len(text) > limit {
		text = text[:limit] + "…"
	}
	text = strings.ReplaceAll(text, "@", "@​")
	text = strings.ReplaceAll(text, "![", "!​[")
	text = strings.ReplaceAll(text, "<!--", "<​!--")
	return strings.ToValidUTF8(text, "�")
}

// checkOutput maps the outcome to a check conclusion. Findings are neutral so the
// check informs without blocking merges; a failed run is a visible failure.
func checkOutput(result engine.ReviewResult) (title, summary, conclusion string) {
	report := result.Report
	findings := len(report.Findings)
	switch report.Outcome {
	case core.Completed:
		if findings == 0 {
			return "No issues found", "Diffuse completed and found no issues. This is not proof the change is correct.", "success"
		}
		return fmt.Sprintf("%d issue(s) found", findings), fmt.Sprintf("Diffuse completed and found %d issue(s); see the review.", findings), "neutral"
	case core.Partial:
		return "Partially reviewed", safe("Diffuse reviewed only part of this change: "+report.Reason, 1000), "neutral"
	case core.Cancelled:
		return "Cancelled", "The review was cancelled.", "cancelled"
	default:
		return "Review failed", safe("Diffuse could not complete this review: "+report.Reason, 1000), "failure"
	}
}
