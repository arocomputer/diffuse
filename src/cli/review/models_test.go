package review

import (
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestCrossLabPreviewRespectsProviderBoundaryAndPins(t *testing.T) {
	isolatedHome(t)
	t.Setenv("GITHUB_REPOSITORY", "")
	dir := fixture(t)
	fixtureGit(t, dir, "commit", "-am", "Change\n\nCo-authored-by: Codex <agent@example.invalid>")
	t.Chdir(dir)
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	s := config.Settings{Provider: "opencode", Model: "gpt-example", ReviewModels: config.ReviewModels{
		Deep: "opencode/gpt-deep", Auto: true, Verification: "chatgpt/gpt-verify",
		Alternates: []string{"anthropic/claude-example", "opencode/gpt-other", "opencode/alias"},
		Labs:       map[string]string{"opencode/alias": "moonshot"},
	}}
	if err := config.Save(path, s); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{nil, "opencode · model alias · auto default"},
		{[]string{"--level", "deep"}, "opencode · model gpt-deep"},
		{[]string{"--author-lab", "openai"}, "anthropic · model claude-example"},
		{[]string{"--author-lab", "google"}, "opencode · model gpt-example"},
	} {
		args := append([]string{"review", "--base", "HEAD~1", "--dry-run", "--format", "json", "--verify"}, tc.flags...)
		code, out, diag := invoke(t, args...)
		if code != 0 || !strings.Contains(out, tc.want) || !strings.Contains(out, "verify with chatgpt/gpt-verify") || strings.Contains(out, "agent@example") {
			t.Fatalf("%v: %d %s %s", tc.flags, code, diag, out)
		}
	}
	if code, _, diag := invoke(t, "review", "--level", "medium"); code != 2 || !strings.Contains(diag, "no medium reviewer") {
		t.Fatalf("missing choice: %d %s", code, diag)
	}
}

func TestAutomaticLevelUsesAdmittedScopeAndEscalatesSmallRiskyChanges(t *testing.T) {
	r := report.Request{ChangedFiles: []string{"src/auth/token.go", "readme.md"}, ExcludedFiles: []string{"src/auth/token.go"}}
	if level, _ := automaticLevel(r); level != "default" {
		t.Fatal(level)
	}
	r.Lines = make([]report.ChangedLine, 200)
	if level, _ := automaticLevel(r); level != "medium" {
		t.Fatal(level)
	}
	r.Lines = nil
	r.ExcludedFiles = nil
	if level, _ := automaticLevel(r); level != "deep" {
		t.Fatal(level)
	}
}

func TestConflictingOrUnattributedAuthorsKeepTheReviewer(t *testing.T) {
	if authorLab("opencode/fix", "Fix", []string{"Claude Smith <person@example.invalid>"}) != "" {
		t.Fatal("a gateway is not a lab")
	}
	if authorLab("codex/fix", "[Claude] Fix", nil) != "" || authorLab("", "[Claude] Fix", nil) != "anthropic" {
		t.Fatal("title and branch signals")
	}
	if authorLab("", "[Claude] Fix", []string{"Gemini CLI"}) != "" {
		t.Fatal("conflicting trailer")
	}
}

func TestClaudeReviewsStayLocal(t *testing.T) {
	s := config.Settings{Provider: config.Claude}
	if err := (options{publish: true}).allows(s); err == nil {
		t.Fatal("a published review used the operator's Claude sign-in")
	}
	if err := (options{}).allows(s); err != nil {
		t.Fatal(err)
	}
}
