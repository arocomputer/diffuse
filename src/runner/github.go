// Package runner runs GitHub reviews on the operator's machine.
package runner

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/publish/github"
)

const api = "https://api.github.com"
const exchange = "https://api.aro.computer/diffuse/github/token"

// ErrUnapproved indicates the App needs an administrator approval.
var ErrUnapproved = errors.New("machine approval required")

var client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func credential(ctx context.Context) (string, error) {
	if token := os.Getenv("GH_TOKEN"); token != "" {
		return token, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com")
	cmd.Dir = "/"
	out, err := cmd.Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		return "", errors.New("sign in with gh auth login --hostname github.com --web or set GH_TOKEN")
	}
	return strings.TrimSpace(string(out)), nil
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (r repo) assertion(key ed25519.PrivateKey, now time.Time) string {
	var nonce [16]byte
	rand.Read(nonce[:])
	payload := map[string]any{
		"sub": r.Name, "aud": exchange, "jti": encode(nonce[:]),
		"iat": now.Unix(), "exp": now.Unix() + 60,
		"repository_id": fmt.Sprint(r.ID), "repository_owner_id": fmt.Sprint(r.Owner.ID),
	}
	if r.Approval != nil {
		payload["approval"] = r.Approval
	}
	claims, _ := json.Marshal(payload)
	unsigned := encode([]byte(`{"alg":"EdDSA","typ":"JWT"}`)) + "." + encode(claims)
	return unsigned + "." + encode(ed25519.Sign(key, []byte(unsigned)))
}

func (r repo) grant(ctx context.Context, key ed25519.PrivateKey) (github.Target, error) {
	var grant struct{ Token, Login string }
	req, _ := http.NewRequestWithContext(ctx, "POST", exchange, nil)
	req.Header.Set("Authorization", "Machine "+r.assertion(key, time.Now()))
	req.Header.Set("X-Diffuse-Repository", r.Name)
	resp, err := client.Do(req)
	if err != nil {
		return github.Target{}, errors.New("cannot reach Diffuse Agent")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 && r.Approval != nil {
		return github.Target{}, ErrUnapproved
	}
	if resp.StatusCode != 200 {
		return github.Target{}, fmt.Errorf("Diffuse Agent HTTP %d, check installation and machine approval", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&grant) != nil || grant.Token == "" || !strings.HasSuffix(grant.Login, "[bot]") {
		return github.Target{}, errors.New("invalid Diffuse Agent response")
	}
	return github.Target{API: api, Repo: r.Name, RepositoryID: r.ID, Token: grant.Token, BotLogin: grant.Login}, nil
}

func revoke(token string) error {
	req, _ := http.NewRequest("DELETE", api+"/installation/token", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("token revocation failed")
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		return fmt.Errorf("token revocation HTTP %d", resp.StatusCode)
	}
	return nil
}

type limited struct{ until time.Time }

func (e limited) Error() string {
	return "GitHub rate limit, retry after " + e.until.UTC().Format(time.RFC3339)
}

func get(ctx context.Context, token, path, tag string, out any) (http.Header, int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", api+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, errors.New("GitHub unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 304 && tag != "" {
		return resp.Header, 304, nil
	}
	if resp.StatusCode == 429 || resp.StatusCode == 403 {
		after, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		if after > 0 || resp.StatusCode == 429 || resp.Header.Get("X-RateLimit-Remaining") == "0" {
			until := time.Now().Add(time.Duration(max(60, after)) * time.Second)
			if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && resp.Header.Get("X-RateLimit-Remaining") == "0" && time.Unix(reset, 0).After(until) {
				until = time.Unix(reset, 0)
			}
			return nil, resp.StatusCode, limited{until}
		}
	}
	if resp.StatusCode != 200 {
		return resp.Header, resp.StatusCode, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return nil, 0, errors.New("incomplete GitHub response")
	}
	return resp.Header, 200, nil
}

type page struct {
	tag   string
	pulls []github.Pull
	more  bool
}

func (r repo) scan(ctx context.Context, token string, old []page) ([]page, error) {
	var pages []page
	for i := 0; i < 100; i++ {
		var p page
		if i < len(old) {
			p = old[i]
		}
		url := fmt.Sprintf("/repos/%s/pulls?state=open&per_page=100&page=%d", r.Name, i+1)
		var pulls []github.Pull
		h, status, err := get(ctx, token, url, p.tag, &pulls)
		if err != nil {
			return nil, err
		}
		if status == 200 {
			p = page{tag: h.Get("ETag"), pulls: pulls, more: strings.Contains(h.Get("Link"), `rel="next"`)}
		}
		pages = append(pages, p)
		if !p.more {
			return pages, nil
		}
	}
	return nil, errors.New("too many open pull requests")
}

func fetch(ctx context.Context, dir, token, name, base, head string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "http.followRedirects=false"}, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https"}
		if args[0] == "fetch" {
			cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.https://github.com/.extraheader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)))
		}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("git %s failed", args[0])
		}
		return nil
	}
	if err := run("init", "--template=", "-q"); err != nil {
		return err
	}
	if err := run("fetch", "--no-tags", "--no-recurse-submodules", "--no-auto-maintenance", "https://github.com/"+name+".git", base, head); err != nil {
		return err
	}
	return run("update-ref", "--no-deref", "HEAD", head)
}

// CheckGitHub checks local GitHub authentication without returning credentials.
func CheckGitHub(ctx context.Context) error {
	_, err := credential(ctx)
	return err
}

// Choices returns recently active repositories visible to the local GitHub account.
func Choices(ctx context.Context) ([]string, error) {
	token, err := credential(ctx)
	if err != nil {
		return nil, err
	}
	var list []repo
	if _, _, err := get(ctx, token, "/user/repos?sort=pushed&per_page=100", "", &list); err != nil {
		return nil, err
	}
	var names []string
	for _, r := range list {
		if ValidName(r.Name) {
			names = append(names, r.Name)
		}
	}
	return names, nil
}
