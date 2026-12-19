package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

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

func (c *client) post(ctx context.Context, path string, body any) (int, error) {
	return c.send(ctx, http.MethodPost, path, body)
}

// GitHub has no atomic head condition for comment writes. Check after paging
// through comments and again on every fallback or subsequent write.
func (c *client) send(ctx context.Context, method, path string, body any) (int, error) {
	current, err := c.currentHead(ctx)
	if err != nil {
		return 0, err
	}
	if current != c.target.HeadSHA {
		return 0, fmt.Errorf("reviewed commit %.12s is not the pull request head %.12s; the pull request moved on, review its new head commit", c.target.HeadSHA, current)
	}
	status, _, err := c.do(ctx, method, path, body)
	if err != nil {
		return status, err
	}
	if status < 200 || status > 299 {
		return status, fmt.Errorf("GitHub returned HTTP %d", status)
	}
	return status, nil
}

// GitHub clears Line on outdated comments. OriginalLine keeps their original location.
type item struct {
	ID           int64  `json:"id"`
	Body         string `json:"body"`
	Path         string `json:"path"`
	Line         int    `json:"line"`
	OriginalLine int    `json:"original_line"`
	Side         string `json:"side"`
	CreatedAt    string `json:"created_at"`
	SubmittedAt  string `json:"submitted_at"`
	User         struct {
		Type  string `json:"type"`
		Login string `json:"login"`
	} `json:"user"`
}

func (c *client) own(it item) bool {
	return it.User.Type == "Bot" && it.User.Login == c.target.BotLogin
}

func (c *client) currentHead(ctx context.Context) (string, error) {
	status, data, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", c.target.Repo, c.target.Number), nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("GitHub returned HTTP %d reading the pull request", status)
	}
	var pull Pull
	if json.Unmarshal(data, &pull) != nil || !commitSHA.MatchString(pull.Head.SHA) {
		return "", errors.New("GitHub returned an unreadable pull request")
	}
	if c.target.RepositoryID != 0 && (!pull.Eligible(c.target.RepositoryID) || pull.Number != c.target.Number || pull.Base.SHA != c.target.BaseSHA || pull.Base.Ref != c.target.BaseRef) {
		return "", errors.New("pull request is no longer eligible for this review")
	}
	return pull.Head.SHA, nil
}

// list fails on incomplete pagination because a missing marker could duplicate a finding.
func (c *client) list(ctx context.Context, path string) ([]item, error) {
	kind := path[strings.LastIndex(path, "/")+1:]
	var all []item
	for page := 1; ; page++ {
		status, data, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?per_page=100&page=%d", path, page), nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("GitHub returned HTTP %d listing %s", status, kind)
		}
		var items []item
		if json.Unmarshal(data, &items) != nil || items == nil {
			return nil, errors.New("GitHub returned an unreadable list")
		}
		if len(all)+len(items) > maxPages*100 {
			return nil, fmt.Errorf("the pull request has more than %d %s; not publishing", maxPages*100, kind)
		}
		all = append(all, items...)
		if len(items) < 100 {
			return all, nil
		}
	}
}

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
