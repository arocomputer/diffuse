package github

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestReportedListsTheBotsOwnFindingsNewestFirst(t *testing.T) {
	api := &fakeAPI{}
	target := setup(t, api)
	if _, err := Publish(context.Background(), target, "id", rated()); err != nil {
		t.Fatal(err)
	}
	api.reviewComments = append(api.reviewComments, posted{"planted " + "<!-- diffuse:finding:" + report.Fingerprint(defect) + " -->", false, ""})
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
	comments := inlineComments([]report.Finding{removed})
	if len(comments) != 1 || comments[0].Side != "LEFT" || comments[0].Line != removed.Line {
		t.Fatal(comments)
	}
	body := foldFindings([]report.Finding{removed})
	if got := folded(body); len(got) != 1 || !got[0].Removed || got[0].Path != removed.Path || got[0].Line != removed.Line {
		t.Fatal(body, got)
	}
	if report.Fingerprint(removed) == report.Fingerprint(defect) {
		t.Fatal("different sides collided")
	}
}

func TestReproductionLinkSurvivesInlineAndFoldedPublishing(t *testing.T) {
	f := defect
	f.Recording = strings.Repeat("a", 64) + ".webm"
	f.VideoBase = "https://media.example.test/review"
	for _, fold := range []bool{false, true} {
		api := &fakeAPI{rejectLines: fold}
		target := setup(t, api)
		if _, err := Publish(t.Context(), target, "id", result(report.Completed, f)); err != nil {
			t.Fatal(err)
		}
		comments := api.reviewComments
		if fold {
			comments = api.reviews
		}
		if len(comments) != 1 || !strings.Contains(comments[0].body, "[Watch reproduction]("+f.VideoBase+"/"+f.Recording+")") {
			t.Fatal(comments)
		}
	}
}
