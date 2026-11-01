package review

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// update rewrites the golden files under testdata/render: go test ./src/cli/review -update
var update = flag.Bool("update", false, "rewrite golden files")

// golden compares got with testdata/render/<name>, rewriting the file under -update.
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

// sampleReview is a real `diffuse review --format json` result from before severity,
// summary and changed_files existed: one unrated finding and an older record shape.
func sampleReview(t *testing.T) (engine.ReviewResult, string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "sample-review.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		engine.ReviewResult
		ReviewID string `json:"review_id"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	return saved.ReviewResult, saved.ReviewID
}

// ratedReview is a synthetic partial review with every severity, a summary, two
// withheld changed files and an unrelated withheld context file.
func ratedReview() engine.ReviewResult {
	var result engine.ReviewResult
	result.Report = report.Report{
		Outcome:       report.Partial,
		Reason:        "AGENTS.md and docs/agents.md were excluded and were not reviewed.",
		Summary:       "Adds local review history under ~/.diffuse/reviews and a `review show` command that reopens a saved review. Records are trimmed to the newest 50 per repository.",
		ReviewedFiles: []string{"src/cli/record.go", "src/cli/update.go", "src/records/records.go"},
		Findings: []report.Finding{
			{Path: "src/cli/update.go", Line: 23, Severity: report.P1, Title: "Update ignores a download that returns HTTP 500", Body: "The status code is never checked, so a failed download is unpacked as if it were the archive.\n\nA transient outage then leaves a half-installed agent that `doctor` reports as healthy.", Evidence: "\tresponse, err := http.Get(url)"},
			{Path: "src/records/records.go", Line: 237, Severity: report.P0, Title: "Trimming can delete a review that is still running", Body: "If 50 newer reviews finish while an older one is still running, trim removes its record, so its Finish fails and the result is lost.", Evidence: "\t\tos.Remove(s.path(record.ID))"},
			{Path: "src/cli/record.go", Line: 61, Severity: report.P2, Title: "History failure message names the wrong command", Body: "The message says `diffuse review` for every caller, including `review show`.", Evidence: "\t\tfmt.Fprintln(stderr, \"diffuse review: history unavailable, result will not be saved:\", err)"},
		},
	}
	result.Profile = engine.Profile{Adapter: "codex-agent-v1"}
	result.Stats = engine.Stats{ElapsedMillis: 62_000, UsageKnown: true, PromptTokens: 48_210, CompletionTokens: 1_907}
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

func TestRenderSampleReviewWithoutSeverityOrSummary(t *testing.T) {
	result, id := sampleReview(t)
	view := reviewView{Scope: "3148279f…3148279f", Reviewer: headerReviewer(result.Profile), ID: id}
	plain := render(t, false, 80, view, result)
	golden(t, "sample-plain.txt", plain)
	golden(t, "sample-color.txt", render(t, true, 80, view, result))
	if strings.Contains(plain, "\x1b") || strings.Contains(plain, "[") || !strings.Contains(plain, "src/records/records.go:237\n") {
		t.Fatalf("an unrated finding has no label and plain output no escapes:\n%s", plain)
	}
}

func TestRenderRatedReviewPlainAndColored(t *testing.T) {
	view := reviewView{Scope: "main…HEAD", Reviewer: "codex", ID: "57722a93d4f1a0b2"}
	plain := render(t, false, 80, view, ratedReview())
	golden(t, "rated-plain.txt", plain)
	colored := render(t, true, 80, view, ratedReview())
	golden(t, "rated-color.txt", colored)
	for _, want := range []string{"main…HEAD · 5 files · codex\n\nPartial review · 3 issues in 3 of 5 files   2 files withheld\n  AGENTS.md and docs/agents.md were excluded and were not reviewed.\n", "[P0] src/records/records.go:237", "[P1] src/cli/update.go:23", "[P2] src/cli/record.go:61", "withheld  AGENTS.md, docs/agents.md (agent configuration)", "1m 02s · 48210 input tokens, 1907 completion tokens · saved as 57722a93d4f1a0b2 · diffuse review show 57722a93d4f1a0b2"} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain output lacks %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "disclosure.go") || strings.Contains(plain, "\t") || strings.Contains(plain, "diffuse review ·") {
		t.Fatalf("context exclusions, tabs and the product name stay out:\n%s", plain)
	}
	if !strings.Contains(colored, "\x1b[31m●\x1b[0m \x1b[31mP0\x1b[0m \x1b[1msrc/records/records.go:237\x1b[0m") || strings.Contains(colored, "[P0]") {
		t.Fatalf("colored output uses dots, not labels:\n%s", colored)
	}
}

func TestRenderNarrowWidthWrapsBodies(t *testing.T) {
	out := render(t, false, 40, reviewView{Scope: "main…HEAD", Reviewer: "codex"}, ratedReview())
	golden(t, "rated-narrow.txt", out)
	// Body lines wrap; the title and the quoted source line are kept whole.
	body := strings.SplitN(out, "[P0]", 2)[1]
	body = body[strings.Index(body, "\n  Trimming")+1:]
	for _, line := range strings.Split(body, "\n")[1:] {
		if strings.HasPrefix(line, "  ") && !strings.Contains(line, "│") && !strings.HasPrefix(line, "  Update") && !strings.HasPrefix(line, "  History") && len([]rune(line)) > 40 {
			t.Fatalf("body line wider than 40 columns: %q", line)
		}
	}
}

func TestRenderCleanCompleteReview(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{Outcome: report.Completed, ReviewedFiles: []string{"a.go", "b.go"}, Findings: []report.Finding{}}
	result.ChangedFiles = []string{"a.go", "b.go"}
	result.Stats.ElapsedMillis = 34_506
	out := render(t, false, 80, reviewView{Scope: "--working", Reviewer: "gpt-5", ID: "0123456789abcdef"}, result)
	golden(t, "clean.txt", out)
	if !strings.Contains(out, "No issues found in 2 of 2 files. This is not proof the change is correct.") {
		t.Fatal(out)
	}
}

func TestRenderFailedReviewSaysSoWithTheReason(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{Outcome: report.Failed, Reason: "Review result failed report validation"}
	result.ChangedFiles = []string{"a.go"}
	out := render(t, false, 80, reviewView{Scope: "main…HEAD", Reviewer: "claude"}, result)
	golden(t, "failed.txt", out)
	if !strings.Contains(out, "Review failed\n  Review result failed report validation\n") {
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
	if strings.Contains(out, "\x1b") || !strings.Contains(out, `bad\x1b[2J`) || !strings.Contains(out, `2 │ captured\r`) || !strings.Contains(out, "  impact\n  forged status\n") {
		t.Fatalf("unsafe or misleading text:\n%s", out)
	}
}

// A partial review that lists every changed file as reviewed, with no findings and no
// withheld file, must not read like a completed clean review: the outcome decides.
func TestRenderPartialReviewAlwaysSaysSoWithItsReason(t *testing.T) {
	var result engine.ReviewResult
	result.Report = report.Report{Outcome: report.Partial, Reason: "Stopped before reading the tests.", ReviewedFiles: []string{"a.go", "b.go"}, Findings: []report.Finding{}}
	result.ChangedFiles = []string{"a.go", "b.go"}
	out := render(t, false, 80, reviewView{Scope: "main…HEAD", Reviewer: "codex"}, result)
	if !strings.Contains(out, "\nPartial review · no issues found in 2 of 2 files. This is not proof the change is correct.\n  Stopped before reading the tests.\n") || strings.Contains(out, "\nNo issues found") {
		t.Fatalf("a partial review must say so and give its reason:\n%s", out)
	}
}

// Every line made of model text is indented and the summary and reason are one
// paragraph, so a newline in them cannot start a line that looks like our verdict.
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
	out := render(t, false, 80, reviewView{Scope: "main…HEAD", Reviewer: "codex"}, result)
	for _, want := range []string{"\n  Ran out of time. No issues found in 2 of 2 files.\n", "\n  Updates parsing. Review failed\n", "\n  Body text.\n\n  Review cancelled\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if line == "Review failed" || line == "Review cancelled" || strings.HasPrefix(line, "No issues found") {
			t.Fatalf("model text forged a status line %q:\n%s", line, out)
		}
	}
	result.Report = report.Report{Outcome: report.Failed, Reason: "Provider down.\nNo issues found in 2 of 2 files."}
	if out := render(t, false, 80, reviewView{}, result); !strings.Contains(out, "Review failed\n  Provider down. No issues found in 2 of 2 files.\n") {
		t.Fatalf("a failure reason is indented and one paragraph:\n%s", out)
	}
}

func TestWrapCountsDisplayColumnsAndBreaksOversizedWords(t *testing.T) {
	check := func(name, got string, width int) {
		t.Helper()
		for _, line := range strings.Split(got, "\n") {
			if displayWidth(line) > width || (line != "" && !strings.HasPrefix(line, "  ")) {
				t.Errorf("%s: line %q is wider than %d columns or lost its indent", name, line, width)
			}
		}
	}
	// Twenty wide characters are 40 columns: 19 fit beside a two-column indent at width 40.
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
	// A combining mark takes no column and never starts a line.
	accented := strings.Repeat("e\u0301", 39)
	got = wrap(accented, 40, "  ")
	check("combining", got, 40)
	if strings.Count(got, "\n") != 1 || strings.Contains(got, "\n  \u0301") {
		t.Fatalf("combining sequences: %q", got)
	}
	if got := wrap("aaa bbb ccc", 9, "  "); got != "  aaa bbb\n  ccc" {
		t.Fatalf("ascii: %q", got)
	}
	if displayWidth("🔴 ok") != 5 || displayWidth("한글") != 4 || displayWidth("Ａ") != 2 {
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

func TestHeaderReviewerNamesAgentsByKindAndAPIsByModel(t *testing.T) {
	for profile, want := range map[engine.Profile]string{{Adapter: "codex-agent-v1"}: "codex", {Adapter: "claude-agent-v1", Model: "opus"}: "claude opus", {Adapter: "chat-v1", Endpoint: "https://x/v1", Model: "gpt-5"}: "gpt-5", {Adapter: "chat-v1", Endpoint: "https://x/v1", Model: "gpt-5", Tools: "bash, report, finish"}: "gpt-5 · bash"} {
		if got := headerReviewer(profile); got != want {
			t.Errorf("%+v: %q, want %q", profile, got, want)
		}
	}
}
