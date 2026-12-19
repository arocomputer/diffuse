package watch

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func stub(t *testing.T, f transport) {
	t.Helper()
	saved := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = saved })
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestRegistrationKeepsMachineKeyLocalAndStable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DIFFUSE_HOME", dir)
	t.Setenv("GH_TOKEN", "local-only")
	var assertion string
	revoked := false
	stub(t, func(req *http.Request) (*http.Response, error) {
		auth := req.Header.Get("Authorization")
		if req.URL.String() == exchange && strings.HasPrefix(auth, "Machine ") {
			assertion = strings.TrimPrefix(auth, "Machine ")
			return response(200, `{"token":"write","login":"sample[bot]"}`), nil
		}
		if req.URL.String() == api+"/installation/token" && req.Method == "DELETE" && auth == "Bearer write" {
			revoked = true
			return response(204, ""), nil
		}
		if req.URL.String() != api+"/repos/org/project" || req.Header.Get("Authorization") != "Bearer local-only" {
			t.Fatal("unexpected destination or identity")
		}
		return response(200, `{"id":42,"full_name":"org/project","owner":{"id":3}}`), nil
	})
	args := []string{"connect", "github", "org/project"}
	var out strings.Builder
	if err := command(args, &out); err != nil || assertion != "" {
		t.Fatalf("local registration: %v", err)
	}
	first := out.String()
	if err := command(args, &out); err != nil || !revoked {
		t.Fatalf("verification: %v, revoked %t", err, revoked)
	}
	path := filepath.Join(dir, "watch")
	m, err := load(path)
	if err != nil || len(m.Repos) != 1 {
		t.Fatalf("registration: %v", err)
	}
	info, err := os.Stat(filepath.Join(path, "machine.key"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("key permissions")
	}
	key := ed25519.NewKeyFromSeed(m.Seed)
	public := key.Public().(ed25519.PublicKey)
	if !strings.Contains(first, "3:42:"+encode(public)) || strings.Contains(first, encode(m.Seed)) || strings.Contains(first, "local-only") {
		t.Fatal("incorrect approval")
	}
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		t.Fatal("missing machine assertion")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(public, []byte(parts[0]+"."+parts[1]), sig) {
		t.Fatal("invalid signed assertion")
	}
}

func TestScanRevalidatesEveryPageAndPreservesQueuedPulls(t *testing.T) {
	round := 0
	stub(t, func(req *http.Request) (*http.Response, error) {
		page := req.URL.Query().Get("page")
		if round > 0 {
			if req.Header.Get("If-None-Match") != page {
				t.Fatal("wrong page validator")
			}
			if page == "1" {
				return response(304, ""), nil
			}
		}
		res := response(200, fmt.Sprintf(`[{"number":%s%d}]`, page, round))
		res.Header.Set("ETag", page)
		if page == "1" {
			res.Header.Set("Link", `<https://api.github.com/test>; rel="next"`)
		}
		return res, nil
	})
	var pages []page
	for ; round < 2; round++ {
		var err error
		pages, err = (repo{Name: "org/project"}).scan(t.Context(), "read", pages)
		if err != nil || len(pages) != 2 || pages[0].pulls[0].Number != 10 || pages[1].pulls[0].Number != 20+round {
			t.Fatalf("scan %d: %v %v", round, pages, err)
		}
	}
}

func TestRetryPublishesSavedReviewWithoutRunningModelOrDuplicatingSummary(t *testing.T) {
	dir := t.TempDir()
	r := repo{ID: 42, Name: "org/project"}
	r.Owner.ID = 3
	p := github.Pull{Number: 7, State: "open"}
	p.Head.Repo.ID, p.Base.Repo.ID = 42, 42
	p.Head.SHA, p.Base.SHA = strings.Repeat("a", 40), strings.Repeat("b", 40)
	p.Base.Ref = "main"
	path := filepath.Join(dir, "jobs", "42-7.json")
	j, _ := loadJob(path, p)
	j.Pending = &engine.ReviewResult{}
	j.Pending.Report = report.Report{Outcome: report.Completed, Identity: report.ChangeIdentity{HeadSHA: j.Head, BaseSHA: j.Base}}
	if err := write(path, j); err != nil {
		t.Fatal(err)
	}
	var summary string
	grants, revoked, checks, posts := 0, 0, 0, 0
	stub(t, func(req *http.Request) (*http.Response, error) {
		auth := req.Header.Get("Authorization")
		if req.URL.String() == exchange {
			if !strings.HasPrefix(auth, "Machine ") {
				t.Fatal("unexpected machine credential")
			}
			grants++
			return response(200, `{"token":"write","login":"sample[bot]"}`), nil
		}
		if req.URL.Host != "api.github.com" {
			t.Fatal("unexpected host")
		}
		switch {
		case req.Method == "DELETE" && auth == "Bearer write":
			revoked++
			return response(204, ""), nil
		case strings.HasSuffix(req.URL.Path, "/pulls/7"):
			data, _ := json.Marshal(p)
			return response(200, string(data)), nil
		case req.Method == "GET":
			if strings.Contains(req.URL.Path, "/issues/") && summary != "" {
				return response(200, fmt.Sprintf(`[{"id":1,"body":%s,"user":{"type":"Bot","login":"sample[bot]"}}]`, summary)), nil
			}
			return response(200, "[]"), nil
		case strings.HasSuffix(req.URL.Path, "/check-runs"):
			checks++
			if checks == 1 {
				return response(502, ""), nil
			}
			return response(201, "{}"), nil
		case strings.Contains(req.URL.Path, "/issues/") && auth == "Bearer write":
			posts++
			var data struct{ Body json.RawMessage }
			if err := json.NewDecoder(req.Body).Decode(&data); err != nil {
				t.Fatal(err)
			}
			summary = string(data.Body)
			return response(201, "{}"), nil
		}
		t.Fatal("unexpected call")
		return nil, nil
	})
	run := func() error {
		w := runner{dir: dir, key: ed25519.NewKeyFromSeed(make([]byte, 32)), log: t.Logf}
		return w.visit(t.Context(), r, p, "read", false)
	}
	if err := run(); err == nil {
		t.Fatal("lost publication error")
	}
	j, err := loadJob(path, p)
	if err != nil || j.Pending == nil || j.Published || j.Retry.IsZero() {
		t.Fatal("review lost on check failure")
	}
	j.Retry = time.Time{}
	if err := write(path, j); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := run(); err != nil {
			t.Fatal(err)
		}
	}
	if grants != 2 || revoked != 2 || checks != 2 || posts != 1 {
		t.Fatalf("grants %d revoked %d checks %d posts %d", grants, revoked, checks, posts)
	}
	p.Head.SHA = strings.Repeat("c", 40)
	next, err := loadJob(path, p)
	if err != nil || next.Published || next.Pending != nil {
		t.Fatal("old result followed a new head")
	}
}
