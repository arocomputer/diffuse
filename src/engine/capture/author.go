package capture

import (
	"os"
	"strings"
)

// The author hint: which model family, if any, the reviewed commits say wrote them.
// It is read from the commit messages of the reviewed range and the branch name by
// plain text matching, nothing is executed, and it only ever picks which signed-in
// agent reviews.

// The families Author can name. Unknown is also what every working-tree capture gets,
// since uncommitted work has no messages.
const (
	Anthropic = "anthropic"
	OpenAI    = "openai"
	Google    = "google"
	Other     = "other"
	Unknown   = "unknown"
)

// Author returns the family hint for the commit messages of a reviewed range and the
// branch name they are on: Anthropic for a Claude co-author trailer, "Generated with
// Claude Code" or a claude/ branch; OpenAI for codex or chatgpt mentions or a codex/
// branch; Google for gemini; Other for copilot, cursor or devin; Unknown when nothing
// matches or more than one family does. Matching ignores case.
func Author(messages, branch string) string {
	text, branch := strings.ToLower(messages), strings.ToLower(branch)
	matches := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(text, word) {
				return true
			}
		}
		return false
	}
	var found []string
	if matches("co-authored-by: claude", "generated with claude code") || strings.HasPrefix(branch, "claude/") {
		found = append(found, Anthropic)
	}
	if matches("codex", "chatgpt") || strings.HasPrefix(branch, "codex/") {
		found = append(found, OpenAI)
	}
	if matches("gemini") {
		found = append(found, Google)
	}
	if matches("copilot", "cursor", "devin") {
		found = append(found, Other)
	}
	if len(found) != 1 {
		return Unknown
	}
	return found[0]
}

// author reads the hint for the commits in base..head: their messages and the current
// branch, or GITHUB_HEAD_REF when HEAD is detached as in a CI checkout. A reading
// problem is Unknown, never a capture failure.
func (g gitReader) author(base, head string) string {
	messages, err := g.run(1<<20, "log", "--format=%B", "--max-count=200", "--end-of-options", base+".."+head)
	if err != nil {
		return Unknown
	}
	branch, err := g.run(4096, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		branch = []byte(os.Getenv("GITHUB_HEAD_REF"))
	}
	return Author(string(messages), strings.TrimSpace(string(branch)))
}
