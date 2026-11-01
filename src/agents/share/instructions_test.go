package share

import (
	"strings"
	"testing"
)

// One judgment for every reviewer: the agent brief and the tool reviewer's prompt share
// the body and differ only in how they finish, the agent keeping the JSON contract.
func TestAgentPromptSharesTheBodyAndKeepsTheJSONContract(t *testing.T) {
	for _, section := range []string{"<what-to-report>", "<how-to-work>", "<examples>", "<untrusted-content>", "report it at once"} {
		if !strings.Contains(body, section) || !strings.HasPrefix(Instructions, body) || !strings.HasPrefix(Prompt, body) {
			t.Fatalf("%s is not in both briefs", section)
		}
	}
	if strings.Count(Instructions, "<finishing>") != 1 || !strings.Contains(Instructions, "call\nfinish") || strings.Contains(Instructions, "JSON") {
		t.Fatalf("tools finishing = %q", Instructions[len(body):])
	}
	if strings.Count(Prompt, "<finishing>") != 1 || !strings.Contains(Prompt, `{"outcome": "completed" or "partial", "reviewed_files"`) || !strings.Contains(Prompt, "change.diff") || strings.Contains(Prompt, "call finish") {
		t.Fatalf("agent finishing = %q", Prompt[len(body):])
	}
}
