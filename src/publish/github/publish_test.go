package github

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// update rewrites the golden files under testdata: go test ./src/publish/github -update
var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(want) != got {
		t.Fatalf("%s differs from the golden file; got:\n%s", name, got)
	}
}

var head = strings.Repeat("b", 40)

// posted is a comment or review already on the pull request, by a bot or a person;
// login names a bot other than the publisher's own.
type posted struct {
	body  string
	bot   bool
	login string
}

// fakeAPI plays GitHub: it serves the pull request's current head, lists issue
// comments, review comments and reviews in pages of 100, records what is created or
// edited, and can reject inline comments the way GitHub rejects lines outside the diff.
// Everything a successful publish posts is listed back on the next call, so a second
// run sees the first.
type fakeAPI struct {
	t              *testing.T
	pushAfterPath  string
	prHead         string   // the pull request's current head; the reviewed head when empty
	comments       []posted // issue comments
	reviewComments []posted
	reviews        []posted
	reviewTimes    map[int]string // when a review was submitted, by index; everything else is posted one second per index
	rejectLines    bool
	checkStatus    int
	patchStatus    int                       // refuse edits of the first comment with this status
	calls          []string                  // "review", "comment", "patch", "check", "review-rejected"
	bodies         map[string]map[string]any // last request body per call kind
	locations      map[int]map[string]any    // path and line of each inline review comment, by index
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-token" {
		f.t.Error("missing or wrong token")
	}
	path := r.URL.Path
	if path == f.pushAfterPath {
		defer func() { f.prHead = strings.Repeat("d", 40) }()
	}
	if r.Method == http.MethodGet {
		if strings.HasSuffix(path, "/pulls/7") {
			current := f.prHead
			if current == "" {
				current = head
			}
			fmt.Fprintf(w, `{"number":7,"head":{"sha":%q}}`, current)
			return
		}
		var list []posted
		switch {
		case strings.HasSuffix(path, "/issues/7/comments"):
			list = f.comments
		case strings.HasSuffix(path, "/pulls/7/comments"):
			list = f.reviewComments
		case strings.HasSuffix(path, "/pulls/7/reviews"):
			list = f.reviews
		default:
			f.t.Errorf("unexpected GET %s", path)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var items []map[string]any
		for i := (page - 1) * 100; i < len(list) && i < page*100; i++ {
			kind, login := "User", "octocat"
			if list[i].bot {
				kind, login = "Bot", DefaultBotLogin
			}
			if list[i].login != "" {
				login = list[i].login
			}
			when := fmt.Sprintf("2026-01-01T00:00:%02dZ", i)
			it := map[string]any{"id": i + 1, "body": list[i].body, "user": map[string]string{"type": kind, "login": login}, "created_at": when}
			if strings.HasSuffix(path, "/pulls/7/reviews") {
				delete(it, "created_at")
				if f.reviewTimes[i] != "" {
					when = f.reviewTimes[i]
				}
				it["submitted_at"] = when
			}
			if strings.HasSuffix(path, "/pulls/7/comments") {
				for key, value := range f.locations[i] {
					it[key] = value
				}
			}
			items = append(items, it)
		}
		json.NewEncoder(w).Encode(items)
		return
	}
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	json.Unmarshal(data, &body)
	if f.bodies == nil {
		f.bodies = map[string]map[string]any{}
	}
	record := func(kind string) {
		f.calls = append(f.calls, kind)
		f.bodies[kind] = body
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/check-runs"):
		if f.checkStatus != 0 {
			w.WriteHeader(f.checkStatus)
			return
		}
		record("check")
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/pulls/7/reviews"):
		comments, _ := body["comments"].([]any)
		if f.rejectLines && len(comments) > 0 {
			f.calls = append(f.calls, "review-rejected")
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		record("review")
		f.reviews = append(f.reviews, posted{body["body"].(string), true, ""})
		if f.locations == nil {
			f.locations = map[int]map[string]any{}
		}
		for _, c := range comments {
			inline := c.(map[string]any)
			f.locations[len(f.reviewComments)] = map[string]any{"path": inline["path"], "line": inline["line"]}
			f.reviewComments = append(f.reviewComments, posted{inline["body"].(string), true, ""})
		}
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/issues/7/comments"):
		record("comment")
		f.comments = append(f.comments, posted{body["body"].(string), true, ""})
	case r.Method == http.MethodPatch && strings.Contains(path, "/issues/comments/"):
		id, _ := strconv.Atoi(path[strings.LastIndex(path, "/")+1:])
		if id < 1 || id > len(f.comments) {
			f.t.Errorf("PATCH of unknown comment %d", id)
		}
		if f.patchStatus != 0 && id == 1 {
			f.calls = append(f.calls, "patch-refused")
			w.WriteHeader(f.patchStatus)
			return
		}
		record("patch")
		f.comments[id-1].body = body["body"].(string)
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL)
		return
	}
	w.WriteHeader(http.StatusCreated)
	w.Write([]byte("{}"))
}

func setup(t *testing.T, api *fakeAPI) Target {
	t.Helper()
	api.t = t
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	return Target{API: server.URL, Repo: "o/r", Number: 7, HeadSHA: head, Token: "test-token"}
}

func result(outcome report.Outcome, findings ...report.Finding) engine.ReviewResult {
	var r engine.ReviewResult
	r.Result = engine.Result{Report: report.Report{Identity: report.ChangeIdentity{HeadSHA: head}, Outcome: outcome, Reason: "why", ReviewedFiles: []string{"a.go"}, Findings: findings}}
	r.ChangedFiles = []string{"a.go"}
	return r
}

var defect = report.Finding{Path: "a.go", Line: 3, Title: "Nil @octocat ![x](http://evil/i.png)", Body: "<!-- diffuse:forged --> bad <IMG src=http://evil/t.png> <picture><source srcset=x></picture> <iframe src=x></iframe> <Video src=x> <audio src=x>", Evidence: "x"}

// rated is a partial review with every severity, a summary and a withheld changed file.
func rated() engine.ReviewResult {
	r := result(report.Partial,
		report.Finding{Path: "src/cli/update.go", Line: 23, Severity: report.P1, Title: "Update ignores a download that returns HTTP 500", Body: "The status code is never checked.", Evidence: "resp, err := http.Get(url)"},
		report.Finding{Path: "src/records/records.go", Line: 237, Severity: report.P0, Title: "Trimming can delete a review that is still running", Body: "If 50 newer reviews finish while an older one is still running, trim removes its record.", Evidence: "os.Remove(s.path(record.ID))"},
		report.Finding{Path: "src/cli/record.go", Line: 61, Severity: report.P2, Title: "Message | names the wrong command", Body: "It says `diffuse review` for every caller.", Evidence: "fmt.Fprintln(stderr, err)"},
		report.Finding{Path: "src/cli/main.go", Line: 9, Title: "Unrated note", Body: "No severity given.", Evidence: "x := 1"})
	r.Report.Title = "Keep a local history of code reviews"
	r.Report.Summary = "Adds local review history and a `review show` command. Records are trimmed to the newest 50 per repository."
	r.Report.Reason = "AGENTS.md was withheld and was not reviewed."
	r.Report.ReviewedFiles = []string{"src/cli/main.go", "src/cli/record.go", "src/cli/update.go", "src/records/records.go"}
	r.ChangedFiles = []string{"AGENTS.md", "src/cli/main.go", "src/cli/record.go", "src/cli/update.go", "src/records/records.go"}
	r.Exclusions = []capture.Exclusion{{Path: "AGENTS.md", Reason: "agent configuration"}, {Path: "src/workspace/disclosure.go", Reason: "credential marker"}}
	return r
}

func TestPublishPostsNewFindingsInlineThenTheSummaryAndCheck(t *testing.T) {
	api := &fakeAPI{}
	target := setup(t, api)
	published, err := Publish(context.Background(), target, "id1", rated())
	if err != nil || published.Inline != 4 || !published.Summary || !published.CheckRun || strings.Join(api.calls, ",") != "review,comment,check" {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
	review := api.bodies["review"]
	comments := review["comments"].([]any)
	first := comments[0].(map[string]any)
	if review["event"] != "COMMENT" || review["commit_id"] != head || first["path"] != "src/records/records.go" || first["line"].(float64) != 237 || first["side"] != "RIGHT" {
		t.Fatalf("review = %+v", review)
	}
	golden(t, "inline.md", first["body"].(string))
	if unrated := comments[3].(map[string]any)["body"].(string); !strings.HasPrefix(unrated, "**Unrated note**\n") || strings.Contains(unrated, "🔴") || strings.Contains(unrated, "🟡") {
		t.Fatalf("an unrated finding has no label: %q", unrated)
	}
	golden(t, "summary.md", strings.ReplaceAll(api.bodies["comment"]["body"].(string), target.API, "https://github.com"))
	check := api.bodies["check"]
	output := check["output"].(map[string]any)
	golden(t, "check.txt", fmt.Sprintf("%s\n%s\n%s\n", check["conclusion"], output["title"], output["summary"]))
	// The bot and the check are already called diffuse; the text never repeats the name.
	if check["name"] != "diffuse" {
		t.Fatalf("check name = %v", check["name"])
	}
	for name, text := range map[string]string{"review": review["body"].(string), "inline": first["body"].(string), "summary": api.bodies["comment"]["body"].(string), "check": output["title"].(string) + output["summary"].(string)} {
		if strings.Contains(withoutMarkers(text), "Diffuse") {
			t.Errorf("%s names the product: %q", name, text)
		}
	}
}

var markers = regexp.MustCompile(`<!-- diffuse:[^>]* -->`)

// withoutMarkers strips the hidden markers, which may name diffuse, from a body.
func withoutMarkers(text string) string { return markers.ReplaceAllString(text, "") }

func TestSummaryCommentIsEditedInPlaceAndCountsReviews(t *testing.T) {
	api := &fakeAPI{}
	target := setup(t, api)
	if _, err := Publish(context.Background(), target, "id1", rated()); err != nil {
		t.Fatal(err)
	}
	// A second publish on the same head: no inline comment is repeated, the summary is
	// edited rather than added, and the check is posted again.
	published, err := Publish(context.Background(), target, "id2", rated())
	if err != nil || published.Inline != 0 || published.Repeated != 4 || strings.Join(api.calls, ",") != "review,comment,check,patch,check" || len(api.comments) != 1 {
		t.Fatalf("published %+v, calls %v, comments %d, err %v", published, api.calls, len(api.comments), err)
	}
	if body := api.comments[0].body; !strings.Contains(body, "Review 2 · `bbbbbbbb`") || !strings.Contains(body, "<!-- diffuse:reviews:2 -->") || strings.Count(body, summaryMarker) != 1 {
		t.Fatalf("edited summary = %q", body)
	}
	// A person's comment containing the marker is not Diffuse's summary.
	api = &fakeAPI{comments: []posted{{"mine " + summaryMarker + "<!-- diffuse:reviews:9 -->", false, ""}}}
	if _, err := Publish(context.Background(), setup(t, api), "id1", rated()); err != nil || len(api.comments) != 2 || !strings.Contains(api.comments[1].body, "Review 1 ·") {
		t.Fatalf("a planted summary marker must be ignored: %v %v", api.calls, err)
	}
}

func TestFindingsAlreadyPostedByABotAreNotRepeated(t *testing.T) {
	marker := "<!-- diffuse:finding:" + report.Fingerprint(defect) + " -->"
	// A bot comment with the marker, found on the second page of the listing.
	filler := make([]posted, 100)
	for i := range filler {
		filler[i] = posted{"unrelated", true, ""}
	}
	api := &fakeAPI{reviewComments: append(filler, posted{"earlier\n\n" + marker, true, ""})}
	published, err := Publish(context.Background(), setup(t, api), "id1", result(report.Completed, defect))
	if err != nil || published.Inline != 0 || published.Repeated != 1 || strings.Join(api.calls, ",") != "comment,check" {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
	// The same marker planted by a person must not suppress the finding.
	api = &fakeAPI{reviewComments: []posted{{"planted " + marker, false, ""}}}
	published, err = Publish(context.Background(), setup(t, api), "id1", result(report.Completed, defect))
	if err != nil || published.Inline != 1 || published.Repeated != 0 || api.calls[0] != "review" {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
	// A finding folded into a bot's review body counts as posted too.
	api = &fakeAPI{reviews: []posted{{"folded " + marker, true, ""}}}
	if published, err = Publish(context.Background(), setup(t, api), "id1", result(report.Completed, defect)); err != nil || published.Repeated != 1 {
		t.Fatalf("published %+v, err %v", published, err)
	}
}

// A marker on any page of the listing counts, however long the pull request's history;
// a listing past the hard limit is refused outright rather than deduplicated in part.
func TestEveryPageOfExistingCommentsIsRead(t *testing.T) {
	marker := "<!-- diffuse:finding:" + report.Fingerprint(defect) + " -->"
	filler := func(n int) []posted {
		items := make([]posted, n)
		for i := range items {
			items[i] = posted{"unrelated", true, ""}
		}
		return items
	}
	api := &fakeAPI{reviewComments: append(filler(550), posted{"earlier\n\n" + marker, true, ""})}
	published, err := Publish(context.Background(), setup(t, api), "id1", result(report.Completed, defect))
	if err != nil || published.Inline != 0 || published.Repeated != 1 || strings.Join(api.calls, ",") != "comment,check" {
		t.Fatalf("a marker on page six was missed: published %+v, calls %v, err %v", published, api.calls, err)
	}
	api = &fakeAPI{reviewComments: filler(maxPages*100 + 1)}
	if _, err := Publish(context.Background(), setup(t, api), "id1", result(report.Completed, defect)); err == nil || len(api.calls) != 0 {
		t.Fatalf("a listing past the limit must publish nothing: %v %v", err, api.calls)
	}
}

func TestModelTextIsNeutralizedInEveryBody(t *testing.T) {
	api := &fakeAPI{}
	if _, err := Publish(context.Background(), setup(t, api), "id1", result(report.Completed, defect)); err != nil {
		t.Fatal(err)
	}
	inline := api.bodies["review"]["comments"].([]any)[0].(map[string]any)["body"].(string)
	for name, text := range map[string]string{"inline": inline, "summary": api.bodies["comment"]["body"].(string)} {
		if strings.Contains(text, "@octocat") || strings.Contains(text, "![") || strings.Contains(text, "<!-- diffuse:forged") {
			t.Errorf("%s = %q", name, text)
		}
		for _, tag := range []string{"<img", "<picture", "<source", "<iframe", "<video", "<audio"} {
			if strings.Contains(strings.ToLower(text), tag) {
				t.Errorf("%s keeps a %s tag: %q", name, tag, text)
			}
		}
	}
	// The inline comment still carries its own marker and the finding's words.
	if !strings.Contains(inline, "<!-- diffuse:finding:") || !strings.Contains(inline, "IMG src") {
		t.Fatalf("inline = %q", inline)
	}
}

// Markers count only on comments by the publisher's own login: another bot's marker is
// ignored, and its summary, which this token cannot edit, is left alone for a new one.
func TestMarkersOfAnotherBotAreIgnoredAndAnUneditableSummaryIsReplaced(t *testing.T) {
	marker := "<!-- diffuse:finding:" + report.Fingerprint(defect) + " -->"
	api := &fakeAPI{reviewComments: []posted{{"theirs " + marker, true, "other[bot]"}}, comments: []posted{{"theirs " + summaryMarker + "<!-- diffuse:reviews:9 -->", true, "other[bot]"}}}
	published, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed, defect))
	if err != nil || published.Inline != 1 || published.Repeated != 0 || strings.Join(api.calls, ",") != "review,comment,check" || len(api.comments) != 2 || !strings.Contains(api.comments[1].body, "Review 1 ·") {
		t.Fatalf("published %+v, calls %v, comments %d, err %v", published, api.calls, len(api.comments), err)
	}
	// Under an App's login the same comments are the publisher's own.
	api = &fakeAPI{reviewComments: []posted{{"theirs " + marker, true, "other[bot]"}}, comments: []posted{{"theirs " + summaryMarker + "<!-- diffuse:reviews:9 -->", true, "other[bot]"}}}
	target := setup(t, api)
	target.BotLogin = "other[bot]"
	if published, err := Publish(context.Background(), target, "id", result(report.Completed, defect)); err != nil || published.Repeated != 1 || strings.Join(api.calls, ",") != "patch,check" || !strings.Contains(api.comments[0].body, "Review 10 ·") {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
	// The bot's own summary that GitHub refuses to edit gets a successor, not a failed run.
	api = &fakeAPI{patchStatus: http.StatusForbidden, comments: []posted{{"mine " + summaryMarker + "<!-- diffuse:reviews:3 -->", true, ""}}}
	if published, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed)); err != nil || !published.Summary || strings.Join(api.calls, ",") != "patch-refused,comment,check" || len(api.comments) != 2 {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
}

// Once an uneditable summary has its successor, every later run edits the successor,
// the newest trusted summary; the old one is neither retried nor replaced again.
func TestTheNewestSummaryIsEditedAndAnOldUneditableOneIsNotReplacedAgain(t *testing.T) {
	api := &fakeAPI{patchStatus: http.StatusForbidden, comments: []posted{
		{"old " + summaryMarker + "<!-- diffuse:reviews:3 -->", true, ""},
		{"successor " + summaryMarker + "<!-- diffuse:reviews:4 -->", true, ""},
	}}
	published, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed))
	if err != nil || !published.Summary || strings.Join(api.calls, ",") != "patch,check" || len(api.comments) != 2 {
		t.Fatalf("published %+v, calls %v, comments %d, err %v", published, api.calls, len(api.comments), err)
	}
	if body := api.comments[1].body; !strings.Contains(body, "Review 5 ·") || !strings.HasPrefix(api.comments[0].body, "old ") {
		t.Fatalf("edited the wrong summary: %q / %q", api.comments[0].body, body)
	}
}

func TestPublishFoldsFindingsIntoTheBodyWhenGitHubRejectsTheLines(t *testing.T) {
	api := &fakeAPI{rejectLines: true}
	published, err := Publish(context.Background(), setup(t, api), "id2", result(report.Completed, defect))
	if err != nil || published.Inline != 0 || published.InBody != 1 || strings.Join(api.calls, ",") != "review-rejected,review,comment,check" {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
	if body := api.bodies["review"]["body"].(string); !strings.Contains(body, "a.go:3") || strings.Contains(body, "@octocat") || !strings.Contains(body, "<!-- diffuse:finding:"+report.Fingerprint(defect)+" -->") {
		t.Fatalf("body = %q", body)
	}
}

// When GitHub rejects inline lines, a folded body over the size limit shortens each
// explanation but keeps every fingerprint marker, so no finding is posted twice later.
func TestFoldedReviewKeepsEveryMarkerWhenTruncated(t *testing.T) {
	var findings []report.Finding
	for i := range 16 {
		findings = append(findings, report.Finding{Path: fmt.Sprintf("pkg/file%d.go", i), Line: i + 1, Severity: report.P0, Title: fmt.Sprintf("Finding %d", i), Body: strings.Repeat("x", 4000), Evidence: fmt.Sprintf("line %d", i)})
	}
	api := &fakeAPI{rejectLines: true}
	published, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed, findings...))
	if err != nil || published.InBody != 16 {
		t.Fatalf("published %+v, err %v", published, err)
	}
	body := api.bodies["review"]["body"].(string)
	if len(body) > maxBodyBytes {
		t.Fatalf("body is %d bytes", len(body))
	}
	for _, finding := range findings {
		if !strings.Contains(body, "<!-- diffuse:finding:"+report.Fingerprint(finding)+" -->") || !strings.Contains(body, finding.Title) {
			t.Fatalf("finding %s lost its marker or title", finding.Path)
		}
	}
	if strings.Contains(withoutMarkers(body), "Diffuse") {
		t.Fatalf("the review body names the product: %.80q", body)
	}
	published, err = Publish(context.Background(), setup(t, api), "id", result(report.Completed, findings...))
	if err != nil || published.Repeated != 16 {
		t.Fatalf("a second run must see every folded finding: %+v, err %v", published, err)
	}
}

func TestPublishRefusesAReviewOfAnotherCommit(t *testing.T) {
	api := &fakeAPI{}
	stale := result(report.Completed, defect)
	stale.Report.Identity.HeadSHA = strings.Repeat("c", 40)
	if _, err := Publish(context.Background(), setup(t, api), "id", stale); err == nil || len(api.calls) != 0 {
		t.Fatalf("published a review of a different commit: %v %v", err, api.calls)
	}
	// The job's own head matches, but the pull request has moved on since.
	api = &fakeAPI{prHead: strings.Repeat("d", 40)}
	if _, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed, defect)); err == nil || !strings.Contains(err.Error(), "is not the pull request head dddddddddddd") || len(api.calls) != 0 {
		t.Fatalf("published a review of a superseded head: %v %v", err, api.calls)
	}
}

func TestPushDuringPublicationStopsRemainingWrites(t *testing.T) {
	for _, test := range []struct{ after, writes string }{
		{"/repos/o/r/pulls/7/comments", ""},
		{"/repos/o/r/issues/7/comments", "review"},
	} {
		api := &fakeAPI{pushAfterPath: test.after}
		_, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed, defect))
		if err == nil || !strings.Contains(err.Error(), "pull request moved on") || strings.Join(api.calls, ",") != test.writes {
			t.Fatalf("push after %s: writes %v, error %v", test.after, api.calls, err)
		}
	}
}

// A partial review always says so in the summary and the check and gives its reason,
// even when it lists every changed file as reviewed and withheld nothing.
func TestPartialReviewSaysSoInTheSummaryAndTheCheck(t *testing.T) {
	api := &fakeAPI{}
	partial := result(report.Partial)
	partial.Report.Reason = "Stopped before reading the tests."
	if _, err := Publish(context.Background(), setup(t, api), "id", partial); err != nil {
		t.Fatal(err)
	}
	if body := api.bodies["comment"]["body"].(string); !strings.Contains(body, "> [!WARNING]\n> **Partial review** · Stopped before reading the tests.") || strings.Contains(body, "No issues") {
		t.Fatalf("summary = %q", body)
	}
	check := api.bodies["check"]
	output := check["output"].(map[string]any)
	if check["conclusion"] != "neutral" || output["title"] != "Partial review · 1 of 1 file reviewed" || !strings.Contains(output["summary"].(string), "Stopped before reading the tests.") {
		t.Fatalf("check = %+v", check)
	}
}

func TestOutcomesMapToHonestChecksAndCancelledPostsNothingElse(t *testing.T) {
	for outcome, want := range map[report.Outcome]string{report.Completed: "success", report.Partial: "neutral", report.Failed: "failure", report.Cancelled: "cancelled"} {
		api := &fakeAPI{}
		if _, err := Publish(context.Background(), setup(t, api), "id", result(outcome)); err != nil {
			t.Fatal(outcome, err)
		}
		if api.bodies["check"]["conclusion"] != want {
			t.Errorf("%s: conclusion %v, want %s", outcome, api.bodies["check"]["conclusion"], want)
		}
		if _, posted := api.bodies["comment"]; posted == (outcome == report.Cancelled) {
			t.Errorf("%s: summary posted = %v", outcome, posted)
		}
		if _, posted := api.bodies["review"]; posted {
			t.Errorf("%s: a review without new findings posts no review", outcome)
		}
	}
	// Findings make a completed review neutral; the title says how many and how rated.
	api := &fakeAPI{}
	completed := rated()
	completed.Report.Outcome, completed.Report.Reason = report.Completed, ""
	completed.Report.ReviewedFiles, completed.Exclusions = completed.ChangedFiles, nil
	if _, err := Publish(context.Background(), setup(t, api), "id", completed); err != nil {
		t.Fatal(err)
	}
	if check := api.bodies["check"]; check["conclusion"] != "neutral" || check["output"].(map[string]any)["title"] != "4 issues (1 P0, 1 P1, 1 P2) · 5 of 5 files reviewed" {
		t.Fatalf("check = %+v", check)
	}
}

func TestMissingCheckPermissionDoesNotFailPublication(t *testing.T) {
	api := &fakeAPI{checkStatus: http.StatusForbidden}
	published, err := Publish(context.Background(), setup(t, api), "id", result(report.Completed))
	if err != nil || published.CheckRun || !published.Summary || strings.Join(api.calls, ",") != "comment" {
		t.Fatalf("published %+v, calls %v, err %v", published, api.calls, err)
	}
}

func TestTargetFromEnvReadsActionsEventAndRejectsUnsafeValues(t *testing.T) {
	event := `{"pull_request":{"number":12,"head":{"sha":"` + head + `"}}}`
	env := map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "o/r", "GITHUB_EVENT_PATH": "/event.json"}
	read := func(string) ([]byte, error) { return []byte(event), nil }
	target, err := TargetFromEnv(func(k string) string { return env[k] }, read)
	if err != nil || target.Number != 12 || target.HeadSHA != head || target.API != "https://api.github.com" || target.repositoryURL() != "https://github.com/"+target.Repo {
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
	env = map[string]string{"GITHUB_TOKEN": "t", "GITHUB_REPOSITORY": "o/r", "DIFFUSE_GITHUB_PR": "4", "DIFFUSE_GITHUB_SHA": head, "GITHUB_API_URL": "http://127.0.0.1:9", "DIFFUSE_BOT_LOGIN": "app[bot]"}
	if target, err = TargetFromEnv(func(k string) string { return env[k] }, read); err != nil || target.Number != 4 || target.BotLogin != "app[bot]" {
		t.Fatalf("explicit target: %+v %v", target, err)
	}
}

func TestPersistentIssueKeepsCheckNeutralWithoutReposting(t *testing.T) {
	api := &fakeAPI{}
	review := result(report.Completed)
	review.Report.Rechecks = []report.Recheck{{Previous: "a.go:1 Incorrect sum", Status: "persists", Path: "a.go", Line: 4, Evidence: "a - b", Reason: "The function still subtracts."}}
	if _, err := Publish(t.Context(), setup(t, api), "id", review); err != nil {
		t.Fatal(err)
	}
	summary := api.bodies["comment"]["body"].(string)
	if api.bodies["review"] != nil || api.bodies["check"]["conclusion"] != "neutral" || !strings.Contains(summary, "**persists**") || !strings.Contains(summary, "a.go:4") || strings.Contains(summary, "No findings recorded") {
		t.Fatal(api.calls, summary)
	}
}

// A path can contain Markdown punctuation. The target must still select the
// exact base file and line, and no repository text may supply a trusted marker.
func TestSummaryLinksRemovedLinesToEscapedBasePath(t *testing.T) {
	base := strings.Repeat("a", 40)
	r := result(report.Completed, report.Finding{Removed: true, Path: "src/old #1`.go", Line: 9, Title: "A | B", Body: "A missing guard."})
	r.Report.Identity.BaseSHA = base
	r.Report.Title = "Remove guard " + summaryMarker
	r.Report.Summary = "Return `[]` </details>\n@team ![image](https://example.org)"
	r.Report.ReviewedFiles = []string{summaryMarker}
	target := Target{API: "https://git.example.org/api/v3", Repo: "o/r"}
	body := renderSummary(r, engine.NewView(r), target.repositoryURL(), 1)
	if !strings.Contains(body, "Return `[]`") || !strings.Contains(body, "https://git.example.org/o/r/blob/"+base+"/src/old%20%231%60.go#L9) (base)") || !strings.Contains(body, `A \| B`) || strings.Count(body, summaryMarker) != 1 || strings.Count(body, "</details>") != 1 || strings.Contains(body, "@team") || strings.Contains(body, "![") {
		t.Fatal(body)
	}
}
