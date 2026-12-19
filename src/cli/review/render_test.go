package review

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// update rewrites the golden files under testdata/render: go test ./src/cli/review -update
var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "render", name)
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

func ratedReview() engine.ReviewResult {
	var result engine.ReviewResult
	result.Report = report.Report{
		Outcome:       report.Partial,
		Reason:        "AGENTS.md and docs/agents.md were excluded and were not reviewed.",
		Title:         "Keep a local history of code reviews",
		Summary:       "Adds local review history under ~/.diffuse/reviews and a `review show` command that reopens a saved review. Records are trimmed to the newest 50 per repository.",
		ReviewedFiles: []string{"src/cli/record.go", "src/cli/update.go", "src/records/records.go"},
		Findings: []report.Finding{
			{Path: "src/cli/update.go", Line: 23, Severity: report.P1, Title: "Update ignores a download that returns HTTP 500", Body: "The status code is never checked, so a failed download is unpacked as if it were the archive.\n\nA transient outage then leaves a partial installation that `doctor` reports as healthy.", Evidence: "\tresponse, err := http.Get(url)"},
			{Path: "src/records/records.go", Line: 237, Severity: report.P0, Title: "Trimming can delete a review that is still running", Body: "If 50 newer reviews finish while an older one is still running, trim removes its record, so its Finish fails and the result is lost.", Evidence: "\t\tos.Remove(s.path(record.ID))"},
			{Path: "src/cli/record.go", Line: 61, Severity: report.P2, Title: "History failure message names the wrong command", Body: "The message says `diffuse review` for every caller, including `review show`.", Evidence: "\t\tfmt.Fprintln(stderr, \"diffuse review: history unavailable, result will not be saved:\", err)"},
		},
	}
	result.Excerpts = capture.Snapshot{Diffs: map[string]string{"src/records/records.go": "@@ -235,5 +235,4 @@\n \tfor _, record := range all[retain:] {\n-\t\tif !record.Running {\n-\t\t\tos.Remove(s.path(record.ID))\n-\t\t}\n+\t\ttrimmed++\n+\t\tos.Remove(s.path(record.ID))\n \t}\n"}}.Excerpts(result.Report.Findings)
	result.Profile.Model = "deepseek-v4.1-flash"
	result.Stats = engine.Stats{ElapsedMillis: 62_000, TokenUsage: engine.TokenUsage{UsageKnown: true, PromptTokens: 48_210, CompletionTokens: 1_907}}
	result.ChangedFiles = []string{"AGENTS.md", "docs/agents.md", "src/cli/record.go", "src/cli/update.go", "src/records/records.go"}
	result.Exclusions = []capture.Exclusion{{Path: "AGENTS.md", Reason: "agent configuration"}, {Path: "docs/agents.md", Reason: "agent configuration"}, {Path: "src/workspace/disclosure.go", Reason: "credential marker"}}
	return result
}

func render(t *testing.T, color bool, width int, view reviewView, result engine.ReviewResult) string {
	t.Helper()
	var out bytes.Buffer
	if err := renderReview(&out, term.With(&out, color, color), width, view, result); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestUnratedFindingHasNoPriorityLabel(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{
		Outcome: report.Completed, ReviewedFiles: []string{"main.go"},
		Findings: []report.Finding{{Path: "main.go", Line: 7, Title: "Empty input panics", Body: "No first item exists.", Evidence: "return items[0]"}},
	}
	plain := render(t, false, 80, reviewView{}, result)
	if !strings.Contains(plain, "\n  1. Empty input panics\n    main.go:7\n") || strings.Contains(plain, "\x1b") {
		t.Fatal(plain)
	}
}

func TestRenderRatedReviewPlainAndColored(t *testing.T) {
	t.Setenv("TERM", "xterm")
	t.Setenv("COLORTERM", "")
	t.Setenv("NO_COLOR", "")
	view := reviewView{Scope: "main…HEAD", PullRequestURL: "https://github.com/o/r/pull/12", ID: "57722a93d4f1a0b2"}
	plain := render(t, false, 80, view, ratedReview())
	golden(t, "rated-plain.txt", plain)
	colored := render(t, true, 80, view, ratedReview())
	golden(t, "rated-color.txt", colored)
	if strings.Contains(plain, "disclosure.go") || strings.Contains(plain, "\t") || strings.Contains(plain, "diffuse review ·") {
		t.Fatalf("context exclusions, tabs and the product name stay out:\n%s", plain)
	}
	if !strings.Contains(colored, "\x1b[31m●\x1b[m \x1b[31mP0\x1b[m \x1b[1mTrimming can delete a review that is still running\x1b[m") || strings.Contains(colored, "[P0]") {
		t.Fatalf("colored output uses dots, not labels:\n%s", colored)
	}
}

func TestPullRequestLinkExcludesIndentOnEveryRow(t *testing.T) {
	const link = "https://github.com/o/r/pull/12"
	out := render(t, true, 22, reviewView{PullRequestURL: link}, ratedReview())
	var label string
	for line := range strings.SplitSeq(out, "\n") {
		before, rest, found := strings.Cut(line, ansi.SetHyperlink(link))
		if !found {
			continue
		}
		body, after, closed := strings.Cut(rest, ansi.ResetHyperlink())
		if before != "  " || !closed || after != "" || term.Cells(line) > 22 {
			t.Fatalf("link crosses its visible bounds: %q", line)
		}
		label += ansi.Strip(body)
	}
	if label != link {
		t.Fatalf("clickable text = %q, want %q", label, link)
	}
}

func TestRemovedLinkUsesBaseAndKeepsIndentOutsideTheLink(t *testing.T) {
	r := ratedReview()
	r.Report.Identity = report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40)}
	r.Report.Findings = []report.Finding{{Path: "lib/a b.go", Line: 21, Removed: true, Title: "Removed guard", Evidence: "guard()"}}
	out := render(t, true, 48, reviewView{PullRequestURL: "https://github.com/pull/tools/pull/7"}, r)
	link := "https://github.com/pull/tools/blob/" + r.Report.Identity.BaseSHA + "/lib/a%20b.go#L21"
	if !strings.Contains(out, "\n    "+ansi.SetHyperlink(link)) || !strings.Contains(out, ansi.ResetHyperlink()+"\n") {
		t.Fatal(out)
	}
}

func TestRenderNarrowWidthWrapsBodies(t *testing.T) {
	out := render(t, false, 40, reviewView{Scope: "main…HEAD"}, ratedReview())
	golden(t, "rated-narrow.txt", out)
	for _, line := range strings.Split(out, "\n") {
		if term.Cells(line) > 40 {
			t.Fatalf("line wider than 40 columns: %q", line)
		}
	}
}

func TestRenderCleanCompleteReview(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{Outcome: report.Completed, ReviewedFiles: []string{"a.go", "b.go"}, Findings: []report.Finding{}}
	result.ChangedFiles = []string{"a.go", "b.go"}
	result.Profile.Model = "gpt-5"
	result.Stats.ElapsedMillis = 34_506
	out := render(t, false, 80, reviewView{Scope: "Working tree", ID: "0123456789abcdef"}, result)
	golden(t, "clean.txt", out)
	if !strings.Contains(out, "No findings recorded\n\n  Coverage   2 of 2 files reviewed") {
		t.Fatal(out)
	}
}

func TestRenderFailedReviewSaysSoWithTheReason(t *testing.T) {
	var result engine.ReviewResult
	result.Profile.Model = "deepseek-v4.1-flash"
	result.Report = report.Report{Outcome: report.Failed, Reason: "Review result failed report validation"}
	result.ChangedFiles = []string{"a.go"}
	out := render(t, false, 80, reviewView{Scope: "main…HEAD"}, result)
	golden(t, "failed.txt", out)
	if !strings.Contains(out, "Review failed\n    Review result failed report validation\n") {
		t.Fatal(out)
	}
	result.Report = report.Report{Outcome: report.Cancelled, Reason: "Review cancelled"}
	if out := render(t, false, 80, reviewView{}, result); !strings.Contains(out, "Review cancelled\n\n") {
		t.Fatalf("a cancelled review states it once:\n%s", out)
	}
}

func TestRenderNeutralizesModelControlsAndKeepsEvidence(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{Outcome: report.Partial, Reason: "Source excluded", ReviewedFiles: []string{"a.go"}, Findings: []report.Finding{{Path: "a.go", Line: 2, Title: "bad\x1b[2J", Body: "impact\nforged status", Evidence: "captured\r"}}}
	out := render(t, false, 80, reviewView{}, result)
	if strings.Contains(out, "\x1b") || !strings.Contains(out, `bad\x1b[2J`) || !strings.Contains(out, `2 │ captured\r`) || !strings.Contains(out, "    impact\n    forged status\n") {
		t.Fatalf("unsafe or misleading text:\n%s", out)
	}
}

func TestRenderPartialReviewAlwaysSaysSoWithItsReason(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{Outcome: report.Partial, Reason: "Stopped before reading the tests.", ReviewedFiles: []string{"a.go", "b.go"}, Findings: []report.Finding{}}
	result.ChangedFiles = []string{"a.go", "b.go"}
	out := render(t, false, 80, reviewView{Scope: "main…HEAD"}, result)
	if !strings.Contains(out, "\n  Partial review\n    Stopped before reading the tests.\n") || strings.Contains(out, "No findings recorded") {
		t.Fatalf("a partial review must say so and give its reason:\n%s", out)
	}
}

func TestRenderModelTextCannotForgeAStatusLine(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{
		Outcome:       report.Partial,
		Reason:        "Ran out of time.\n\nNo issues found in 2 of 2 files.",
		Summary:       "Updates   parsing.\n\nReview failed",
		ReviewedFiles: []string{"a.go"},
		Findings:      []report.Finding{{Path: "a.go", Line: 1, Title: "A title", Body: "Body text.\n\nReview cancelled", Evidence: "x"}},
	}
	result.ChangedFiles = []string{"a.go", "b.go"}
	out := render(t, false, 80, reviewView{Scope: "main…HEAD"}, result)
	for _, want := range []string{"\n    Ran out of time. No issues found in 2 of 2 files.\n", "\n  Updates parsing. Review failed\n", "\n    Body text.\n\n    Review cancelled\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if line == "  Review failed" || line == "  Review cancelled" || strings.HasPrefix(line, "  No issues found") {
			t.Fatalf("model text forged a status line %q:\n%s", line, out)
		}
	}
	result.Report = report.Report{Outcome: report.Failed, Reason: "Provider down.\nNo issues found in 2 of 2 files."}
	if out := render(t, false, 80, reviewView{}, result); !strings.Contains(out, "Review failed\n    Provider down. No issues found in 2 of 2 files.\n") {
		t.Fatalf("a failure reason is indented and one paragraph:\n%s", out)
	}
}

func TestWrapCountsDisplayColumnsAndBreaksOversizedWords(t *testing.T) {
	check := func(name, got string, width int) {
		t.Helper()
		for _, line := range strings.Split(got, "\n") {
			if term.Cells(line) > width || (line != "" && !strings.HasPrefix(line, "  ")) {
				t.Errorf("%s: line %q is wider than %d columns or lost its indent", name, line, width)
			}
		}
	}
	cjk := strings.Repeat("界", 20)
	if got := wrap(cjk, 40, "  "); got != "  "+strings.Repeat("界", 19)+"\n  界" {
		t.Fatalf("wide characters: %q", got)
	}
	url := "https://example.com/" + strings.Repeat("segment/", 12) + "file"
	got := wrap("see "+url, 40, "  ")
	check("url", got, 40)
	if lines := strings.Split(got, "\n"); len(lines) < 3 || lines[0] != "  see" || strings.ReplaceAll(strings.Join(lines[1:], ""), "  ", "") != url {
		t.Fatalf("a hard-broken word must be whole once rejoined: %q", got)
	}
	accented := strings.Repeat("e\u0301", 39)
	got = wrap(accented, 40, "  ")
	check("combining", got, 40)
	if strings.Count(got, "\n") != 1 || strings.Contains(got, "\n  \u0301") {
		t.Fatalf("combining sequences: %q", got)
	}
	if got := wrap("aaa bbb ccc", 9, "  "); got != "  aaa bbb\n  ccc" {
		t.Fatalf("ascii: %q", got)
	}
	if term.Cells("🔴 ok") != 5 || term.Cells("한글") != 4 || term.Cells("Ａ") != 2 {
		t.Fatal("emoji, Hangul and fullwidth forms are two columns")
	}
}

func TestRenderWidthClampsToTheLayoutRange(t *testing.T) {
	for measured, want := range map[int]int{0: 80, 60: 60, 200: 100, 5: 20} {
		if got := renderWidth(measured); got != want {
			t.Errorf("renderWidth(%d) = %d, want %d", measured, got, want)
		}
	}
}

func TestMarkdownAllSeparatesWithdrawnFindings(t *testing.T) {
	result := engine.ReviewResult{
		Result:       engine.Result{Report: report.Report{Outcome: report.Completed}},
		Verification: &engine.Verification{Unconfirmed: []report.Finding{{Title: "Withdrawn claim", Path: "x.go", Line: 2}}},
	}
	for _, all := range []bool{false, true} {
		var out bytes.Buffer
		if err := writeReview(&out, "markdown", reviewView{All: all}, result); err != nil {
			t.Fatal(err)
		}
		md := out.String()
		if !strings.Contains(md, "No findings recorded") || strings.Contains(md, "Withdrawn claim") != all || strings.Contains(md, "### Unconfirmed findings") != all {
			t.Fatalf("all=%t: %s", all, md)
		}
	}
}
