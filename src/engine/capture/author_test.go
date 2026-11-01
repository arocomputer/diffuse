package capture

import (
	"context"
	"testing"
)

func TestAuthorMatchesFamiliesByTextAndBranch(t *testing.T) {
	for name, test := range map[string]struct {
		messages, branch, want string
	}{
		"claude trailer":       {"fix: parse\n\nCo-Authored-By: Claude <noreply@anthropic.com>\n", "fix/parse", Anthropic},
		"claude code footer":   {"Generated with Claude Code\n", "", Anthropic},
		"claude branch":        {"fix\n", "claude/fix-parse", Anthropic},
		"codex mention":        {"Implemented with CODEX\n", "", OpenAI},
		"chatgpt":              {"written by ChatGPT\n", "main", OpenAI},
		"codex branch":         {"fix\n", "codex/fix", OpenAI},
		"gemini":               {"Gemini CLI did this\n", "", Google},
		"copilot":              {"Co-authored-by: Copilot\n", "", Other},
		"cursor and devin":     {"cursor and devin\n", "", Other},
		"nothing":              {"fix: parse numbers\n", "feat/parse", Unknown},
		"two families":         {"Co-Authored-By: Claude\nthen reviewed by codex\n", "", Unknown},
		"branch prefix inside": {"fix\n", "feat/claude/x", Unknown},
	} {
		if got := Author(test.messages, test.branch); got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
}

// Committed capture reads the hint from the reviewed range's messages and the branch;
// working-tree capture reads none and is Unknown.
func TestCommittedCaptureReadsTheAuthorHintOfTheRange(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "code.txt", "committed\n")
	fixtureGit(t, dir, "checkout", "-q", "-b", "claude/feature")
	fixtureGit(t, dir, "add", "code.txt")
	fixtureGit(t, dir, "commit", "-qm", "feature")
	committed, err := Capture(context.Background(), dir, Options{Base: "HEAD~1", Committed: true})
	if err != nil {
		t.Fatal(err)
	}
	if committed.Author != Anthropic {
		t.Fatalf("branch hint = %q", committed.Author)
	}
	write(t, dir, "code.txt", "dirty\n")
	working, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if working.Author != Unknown {
		t.Fatalf("working-tree hint = %q", working.Author)
	}
	// A detached HEAD, as in a CI checkout, falls back to the branch CI names; the
	// base commit's own message is outside the range and does not count.
	fixtureGit(t, dir, "checkout", "-q", "--detach")
	fixtureGit(t, dir, "checkout", "-q", "code.txt")
	fixtureGit(t, dir, "commit", "-q", "--allow-empty", "-m", "Co-Authored-By: Claude")
	fixtureGit(t, dir, "checkout", "-q", "--detach")
	write(t, dir, "code.txt", "more\n")
	fixtureGit(t, dir, "add", "code.txt")
	fixtureGit(t, dir, "commit", "-qm", "with codex")
	t.Setenv("GITHUB_HEAD_REF", "codex/feature")
	detached, err := Capture(context.Background(), dir, Options{Base: "HEAD~1", Committed: true})
	if err != nil {
		t.Fatal(err)
	}
	if detached.Author != OpenAI {
		t.Fatalf("detached hint = %q", detached.Author)
	}
}
