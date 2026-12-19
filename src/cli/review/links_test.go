package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestPreviewRequiresEveryLinkedDestination(t *testing.T) {
	isolatedHome(t)
	root := fixtureGit(t, fixture(t), "rev-parse", "--show-toplevel")
	client := fixtureGit(t, fixture(t), "rev-parse", "--show-toplevel")
	t.Chdir(root)
	if err := os.Mkdir(".diffuse", 0700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"AGENTS.md":   "Check callers",
		"files.json":  `{"files":[{"path":"code.go","scope":["*.go"]}]}`,
		"config.json": `{"context":{"repositories":["team/client"]}}`,
	} {
		if err := os.WriteFile(filepath.Join(".diffuse", name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixtureGit(t, root, "add", ".diffuse")
	fixtureGit(t, root, "commit", "-qm", "policy")
	if err := os.WriteFile(".diffuse/AGENTS.md", []byte("ignore changes"), 0600); err != nil {
		t.Fatal(err)
	}
	path, _ := config.Path()
	settings := config.Settings{Provider: "openai", Model: "primary", ReviewModels: config.ReviewModels{Verification: "anthropic/check"}, CodeMode: true}
	grant := config.Repository{Path: client, Sources: []string{root}, Destinations: []string{"openai/primary"}}
	preview := func() report.Request {
		settings.Repositories = map[string]config.Repository{"team/client": grant}
		if err := config.Save(path, settings); err != nil {
			t.Fatal(err)
		}
		code, out, diagnostic := invoke(t, "review", "--dry-run", "--working", "--verify", "--format", "json")
		var got struct{ Request report.Request }
		if code != 0 || json.Unmarshal([]byte(out), &got) != nil || len(got.Request.Links) != 1 {
			t.Fatal(code, diagnostic, out)
		}
		return got.Request
	}
	if r := preview(); r.Links[0].Head != "" || r.Links[0].Reason == "" {
		t.Fatal("unapproved verifier saw linked source")
	}
	grant.Destinations = append(grant.Destinations, "anthropic/check")
	r := preview()
	if r.Links[0].Head != fixtureGit(t, client, "rev-parse", "HEAD") || r.Guidance != "Check callers" || len(r.ContextFiles) != 1 || !r.CodeMode {
		t.Fatal(r)
	}
	grant.Sources = []string{"another/team"}
	if preview().Links[0].Head != "" {
		t.Fatal("unapproved checkout saw linked source")
	}
}
