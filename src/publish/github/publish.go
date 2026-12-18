// Package github posts validated findings, a summary and a check run using the CI job's token.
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
	maxPages         = 100
	maxBodyBytes     = 60000 // GitHub allows 65536 per review or comment body
	maxFindingBytes  = 4000

	summaryMarker = "<!-- diffuse:summary -->"
)

var (
	findingMarker = regexp.MustCompile(`<!-- diffuse:finding:([a-f0-9]{12}) -->`)
	reviewsMarker = regexp.MustCompile(`<!-- diffuse:reviews:([0-9]+) -->`)
	remoteTag     = regexp.MustCompile(`(?i)<(img|picture|source|iframe|video|audio)\b`)
)

// DefaultBotLogin identifies comments posted with the GitHub Actions token.
const DefaultBotLogin = "github-actions[bot]"

var (
	repoName  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	commitSHA = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)
)

type Target struct {
	API     string
	Repo    string
	Number  int
	HeadSHA string
	Token   string
	// BotLogin selects the author whose markers are trusted. Empty uses DefaultBotLogin.
	BotLogin string
}

// TargetFromEnv resolves a PR from a GitHub Actions event or explicit CI overrides.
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

func validRepo(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return repoName.MatchString(repo) && owner != "." && owner != ".." && name != "." && name != ".."
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func newHTTP() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type Published struct {
	Inline   int
	InBody   int
	Repeated int
	Summary  bool
	CheckRun bool
}

// Publish checks the job's head before publishing new findings, the summary
// and a check. A cancelled review posts only the check.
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
			path := fmt.Sprintf("/repos/%s/pulls/%d/reviews", t.Repo, t.Number)
			review := map[string]any{"commit_id": t.HeadSHA, "event": "COMMENT", "body": count(len(fresh), "new issue") + ".", "comments": inlineComments(fresh)}
			status, err := c.post(ctx, path, review)
			if status == http.StatusUnprocessableEntity {
				// GitHub rejects the whole review if any line falls outside the PR diff.
				delete(review, "comments")
				review["body"] = foldFindings(fresh)
				_, err = c.post(ctx, path, review)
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
