package github

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// What the bot posted, inline or folded into a review body, reads back with its
// location and title, newest first by posting time whichever form it took; a
// person's comment and a marker-free body do not.
func TestReportedListsTheBotsOwnFindingsNewestFirst(t *testing.T) {
	api := &fakeAPI{}
	target := setup(t, api)
	if _, err := Publish(context.Background(), target, "id", rated()); err != nil {
		t.Fatal(err)
	}
	api.reviewComments = append(api.reviewComments, posted{"planted " + "<!-- diffuse:finding:" + report.Fingerprint(defect) + " -->", false, ""})
	// One folded review from before the inline comments, one from after them.
	api.reviews = append(api.reviews,
		posted{"2 new issues.\n\n---\n`pkg/a.go:4`\n\n**Folded one**\n\nwhy\n\n<!-- diffuse:finding:000000000000 -->\n\n---\n`pkg/b.go:9`\n\n🟠 **P1** · Folded two\n\nwhy\n\n<!-- diffuse:finding:000000000001 -->", true, ""},
		posted{"1 new issue.\n\n---\n`pkg/c.go:2`\n\n**Folded later**\n\nwhy\n\n<!-- diffuse:finding:000000000002 -->", true, ""})
	api.reviewTimes = map[int]string{len(api.reviews) - 2: "2025-12-31T00:00:00Z", len(api.reviews) - 1: "2026-01-02T00:00:00Z"}
	got, err := Reported(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, p := range got {
		lines = append(lines, p.Path+":"+strconv.Itoa(p.Line)+" "+p.Title)
	}
	want := "pkg/c.go:2 Folded later\nsrc/cli/main.go:9 Unrated note\nsrc/cli/record.go:61 Message | names the wrong command\nsrc/cli/update.go:23 Update ignores a download that returns HTTP 500\nsrc/records/records.go:237 Trimming can delete a review that is still running\npkg/a.go:4 Folded one\npkg/b.go:9 Folded two"
	if got := strings.Join(lines, "\n"); got != want {
		t.Fatalf("reported:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemovedFindingKeepsBaseLocationThroughGitHubFallback(t *testing.T) {
	removed := defect
	removed.Removed = true
	_, comments := renderReview([]report.Finding{removed}, false)
	if len(comments) != 1 || comments[0].Side != "LEFT" || comments[0].Line != removed.Line {
		t.Fatal(comments)
	}
	body, _ := renderReview([]report.Finding{removed}, true)
	if got := folded(body); len(got) != 1 || !got[0].Removed || got[0].Path != removed.Path || got[0].Line != removed.Line {
		t.Fatal(body, got)
	}
	if report.Fingerprint(removed) == report.Fingerprint(defect) {
		t.Fatal("different sides collided")
	}
}
