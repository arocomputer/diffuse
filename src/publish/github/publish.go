// Package github posts a validated review to a GitHub pull request from a CI
// job over the REST API with the job's own token: one summary comment edited in place,
// each finding inline once (found again by its fingerprint marker on a comment written
// by the publisher's own bot login) and a check run. It must not post unless the
// reviewed commit is still the pull request's head, approve or request changes, write
// model text with mentions, images, media or iframe tags or HTML comments intact, or
// name the product.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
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

// newHTTP is the client every GitHub call uses: a short timeout and no redirects.
func newHTTP() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
	rep := result.Report
	if rep.Identity.HeadSHA != t.HeadSHA {
		return Published{}, fmt.Errorf("reviewed commit %.12s is not the pull request head %.12s; check out the head commit before reviewing", rep.Identity.HeadSHA, t.HeadSHA)
	}
	if rep.Outcome != report.Completed && rep.Outcome != report.Partial && rep.Outcome != report.Failed && rep.Outcome != report.Cancelled {
		return Published{}, errors.New("unknown review outcome")
	}
	if t.BotLogin == "" {
		t.BotLogin = DefaultBotLogin
	}
	c := &client{target: t, http: newHTTP()}
	current, err := c.currentHead(ctx)
	if err != nil {
		return Published{}, err
	}
	if current != rep.Identity.HeadSHA {
		return Published{}, fmt.Errorf("reviewed commit %.12s is not the pull request head %.12s; the pull request moved on, review its new head commit", rep.Identity.HeadSHA, current)
	}
	published := Published{}
	view := engine.NewView(result)
	if rep.Outcome != report.Cancelled {
		posted, err := c.postedFindings(ctx)
		if err != nil {
			return Published{}, err
		}
		var fresh []report.Finding
		for _, finding := range view.Findings {
			if print := report.Fingerprint(finding); posted[print] {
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
