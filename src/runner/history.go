package runner

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/publish/github"
)

// Summary is the latest published PR comment, independent of local history.
type Summary struct {
	Title, Body, URL string
	Updated          time.Time
}

// Summaries reads the most recently updated comments with the operator's
// GitHub account. It never requests a bot grant.
func Summaries(ctx context.Context, repo string) ([]Summary, error) {
	if !ValidName(repo) {
		return nil, errors.New("expected OWNER/REPO")
	}
	token, err := credential(ctx)
	if err != nil {
		return nil, err
	}
	prefix := "https://github.com/" + repo + "/pull/"
	var results []Summary
	seen := map[string]bool{}
	for page := 1; page <= 3; page++ {
		var comments []struct {
			URL     string `json:"html_url"`
			Body    string
			Updated time.Time `json:"updated_at"`
			User    struct{ Type, Login string }
		}
		path := fmt.Sprintf("/repos/%s/issues/comments?sort=updated&direction=desc&per_page=100&page=%d", repo, page)
		_, _, err := get(ctx, token, path, "", &comments)
		if err != nil {
			return nil, err
		}
		for _, c := range comments {
			if c.User.Type != "Bot" || c.User.Login != "diffuse-agent[bot]" && c.User.Login != github.DefaultBotLogin {
				continue
			}
			link, _, _ := strings.Cut(c.URL, "#")
			if len(link) <= len(prefix) || !strings.EqualFold(link[:len(prefix)], prefix) {
				continue
			}
			number, err := strconv.Atoi(link[len(prefix):])
			if err != nil || number < 1 || seen[link] {
				continue
			}
			title, body, ok := github.SummaryText(c.Body)
			if !ok {
				continue
			}
			seen[link] = true
			results = append(results, Summary{Title: title, Body: body, URL: link, Updated: c.Updated})
		}
		if len(comments) < 100 {
			break
		}
	}
	return results, nil
}
