package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/runner"
)

var head = strings.Repeat("b", 40)

// fakeAPI records requests and plays GitHub: it lists previously posted reviews and
// can reject inline comments the way GitHub rejects lines outside the diff.
type fakeAPI struct {
	t           *testing.T
	reviews     []string // bodies already on the pull request
	rejectLines bool
	posts       []string
	bodies      map[string]map[string]any
	checkStatus int
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-token" {
		f.t.Error("missing or wrong token")
	}
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/reviews"):
		var list []map[string]string
		for _, body := range f.reviews {
			list = append(list, map[string]string{"body": body})
		}
		json.NewEncoder(w).Encode(list)
	case r.Method == http.MethodPost:
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(data, &body)
		if f.bodies == nil {
			f.bodies = map[string]map[string]any{}
		}
		kind := "review"
		if strings.HasSuffix(r.URL.Path, "/check-runs") {
			kind = "check"
			if f.checkStatus != 0 {
				w.WriteHeader(f.checkStatus)
				return
			}
		} else if comments, _ := body["comments"].([]any); f.rejectLines && len(comments) > 0 {
			f.posts = append(f.posts, "review-rejected")
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		f.posts = append(f.posts, kind)
		f.bodies[kind] = body
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("{}"))
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL)
	}
}

func setup(t *testing.T, api *fakeAPI) Target {
	t.Helper()
	api.t = t
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	return Target{API: server.URL, Repo: "o/r", Number: 7, HeadSHA: head, Token: "test-token"}
}

func result(outcome core.Outcome, findings ...core.Finding) engine.ReviewResult {
	var r engine.ReviewResult
	r.Result = runner.Result{Report: core.ReviewReport{Identity: core.ChangeIdentity{HeadSHA: head}, Outcome: outcome, Reason: "why", Findings: findings}}
	return r
}

var defect = core.Finding{Path: "a.go", Line: 3, Title: "Nil @octocat ![x](http://evil/i.png)", Body: "<!-- diffuse:forged --> bad", Evidence: "x"}

func TestPublishPostsOneReviewAndCheckWithNeutralizedModelText(t *testing.T) {
	api := &fakeAPI{}
	published, err := Publish(context.Background(), setup(t, api), "id1", result(core.Completed, defect))
	if err != nil || published.Inline != 1 || !published.CheckRun || strings.Join(api.posts, ",") != "review,check" {
		t.Fatalf("published %+v, posts %v, err %v", published, api.posts, err)
	}
	review := api.bodies["review"]
	if review["event"] != "COMMENT" || review["commit_id"] != head || !strings.Contains(review["body"].(string), "<!-- diffuse:id1 -->") {
		t.Fatalf("review = %+v", review)
	}
	comment := review["comments"].([]any)[0].(map[string]any)
	text := comment["body"].(string)
	if comment["path"] != "a.go" || comment["line"].(float64) != 3 || comment["side"] != "RIGHT" || strings.Contains(text, "@octocat") || strings.Contains(text, "![") || strings.Contains(text, "<!--") {
		t.Fatalf("comment = %+v", comment)
	}
	if api.bodies["check"]["conclusion"] != "neutral" {
		t.Fatalf("check = %+v", api.bodies["check"])
	}
}

func TestPublishIsIdempotentPerReviewID(t *testing.T) {
	api := &fakeAPI{reviews: []string{"earlier\n\n<!-- diffuse:id1 -->"}}
	published, err := Publish(context.Background(), setup(t, api), "id1", result(core.Completed, defect))
	if err != nil || !published.Skipped || len(api.posts) != 0 {
		t.Fatalf("published %+v, posts %v, err %v", published, api.posts, err)
	}
	api = &fakeAPI{reviews: []string{"unrelated <!-- diffuse:other -->"}}
	if published, err = Publish(context.Background(), setup(t, api), "id1", result(core.Completed)); err != nil || published.Skipped || len(api.posts) != 2 {
		t.Fatalf("a different ID must still post: %+v %v", published, err)
	}
}

func TestPublishFoldsFindingsIntoTheBodyWhenGitHubRejectsTheLines(t *testing.T) {
	api := &fakeAPI{rejectLines: true}
	published, err := Publish(context.Background(), setup(t, api), "id2", result(core.Completed, defect))
	if err != nil || published.Inline != 0 || published.InBody != 1 || strings.Join(api.posts, ",") != "review-rejected,review,check" {
		t.Fatalf("published %+v, posts %v, err %v", published, api.posts, err)
	}
	if body := api.bodies["review"]["body"].(string); !strings.Contains(body, "a.go:3") || strings.Contains(body, "@octocat") {
		t.Fatalf("body = %q", body)
	}
}

func TestPublishRefusesAReviewOfAnotherCommit(t *testing.T) {
	api := &fakeAPI{}
	stale := result(core.Completed, defect)
	stale.Report.Identity.HeadSHA = strings.Repeat("c", 40)
	if _, err := Publish(context.Background(), setup(t, api), "id", stale); err == nil || len(api.posts) != 0 {
		t.Fatalf("published a review of a different commit: %v %v", err, api.posts)
	}
}

func TestOutcomesMapToHonestChecksAndCancelledPostsNoReview(t *testing.T) {
	for outcome, want := range map[core.Outcome]string{core.Completed: "success", core.Partial: "neutral", core.Failed: "failure", core.Cancelled: "cancelled"} {
		api := &fakeAPI{}
		if _, err := Publish(context.Background(), setup(t, api), "id", result(outcome)); err != nil {
			t.Fatal(outcome, err)
		}
		if api.bodies["check"]["conclusion"] != want {
			t.Errorf("%s: conclusion %v, want %s", outcome, api.bodies["check"]["conclusion"], want)
		}
		if _, posted := api.bodies["review"]; posted == (outcome == core.Cancelled) {
			t.Errorf("%s: review posted = %v", outcome, posted)
		}
	}
}

func TestMissingCheckPermissionDoesNotFailPublication(t *testing.T) {
	api := &fakeAPI{checkStatus: http.StatusForbidden}
	published, err := Publish(context.Background(), setup(t, api), "id", result(core.Completed))
	if err != nil || published.CheckRun || len(api.posts) != 1 {
		t.Fatalf("published %+v, posts %v, err %v", published, api.posts, err)
	}
}

func TestTargetFromEnvReadsActionsEventAndRejectsUnsafeValues(t *testing.T) {
	event := `{"pull_request":{"number":12,"head":{"sha":"` + head + `"}}}`
	env := map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "o/r", "GITHUB_EVENT_PATH": "/event.json"}
	read := func(string) ([]byte, error) { return []byte(event), nil }
	target, err := TargetFromEnv(func(k string) string { return env[k] }, read)
	if err != nil || target.Number != 12 || target.HeadSHA != head || target.API != "https://api.github.com" {
		t.Fatalf("target %+v err %v", target, err)
	}
	for name, mutate := range map[string]func(){
		"token": func() { env["GITHUB_TOKEN"] = "" }, "repo": func() { env["GITHUB_REPOSITORY"] = "../x" },
		"api": func() { env["GITHUB_API_URL"] = "http://evil.example" }, "sha": func() { event = `{"pull_request":{"number":1,"head":{"sha":"abc"}}}` },
		"not a pr": func() { event = `{}` },
	} {
		env = map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "o/r", "GITHUB_EVENT_PATH": "/event.json"}
		event = `{"pull_request":{"number":12,"head":{"sha":"` + head + `"}}}`
		mutate()
		if _, err := TargetFromEnv(func(k string) string { return env[k] }, read); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	env = map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "o/r", "DIFFUSE_GITHUB_PR": "4", "DIFFUSE_GITHUB_SHA": head, "GITHUB_API_URL": "http://127.0.0.1:9"}
	if target, err = TargetFromEnv(func(k string) string { return env[k] }, read); err != nil || target.Number != 4 {
		t.Fatalf("explicit target: %+v %v", target, err)
	}
}
