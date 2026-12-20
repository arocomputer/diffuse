package sessions

import (
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestSavedIDIncludesReviewContextInStableOrder(t *testing.T) {
	request := report.Request{
		Identity:     report.ChangeIdentity{HeadSHA: "a", BaseSHA: "b", WorkspaceDigest: "c", DiffDigest: "d", ContextDigest: "e"},
		Instructions: "focus", Reported: []string{"a", "b"}, Guidance: "root",
		ScopedGuidance: []report.DirectoryGuide{{Directory: "src", Text: "rule"}},
	}
	const saved = "b3f5cd8af2f04d46"
	if got := ID(request, "p1"); got != saved {
		t.Fatalf("saved review ID changed to %s", got)
	}
	if ID(request, "p2") == saved {
		t.Fatal("ID ignored the profile")
	}
	request.Identity.DiffDigest = "other"
	if ID(request, "p1") == saved {
		t.Fatal("ID ignored the diff")
	}
}
