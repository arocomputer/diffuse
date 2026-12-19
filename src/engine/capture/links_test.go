package capture

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestLinkPinsOnlyFilteredCommittedContent(t *testing.T) {
	dir, err := filepath.EvalSymlinks(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".diffuse"), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "api.go", "package api\nimport \"example/lib\"\nfunc Use() { lib.Call() }\n")
	write(t, dir, ".env", "SECRET=x")
	write(t, dir, "private.go", "private")
	write(t, dir, ".diffuse/config.json", `{"exclude":["private.go"]}`)
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-qm", "contract")
	write(t, dir, "api.go", "uncommitted")
	const repo = "team/app"
	const prefix = "@linked/team/app/"
	prepare := func(approved map[string]string) Snapshot {
		s := Snapshot{Files: map[string]File{
			"go.mod": {Content: []byte("module example/lib")},
			"lib.go": {Content: []byte("package lib\nfunc Call() {}")},
		}, Request: report.Request{Repositories: []string{repo}}}
		if err := s.Link(t.Context(), approved); err != nil {
			t.Fatal(err)
		}
		return s
	}
	grant := map[string]string{repo: dir}
	first := prepare(grant)
	source := NewSource(first)
	if row, ok := source.HeadLine(prefix+"api.go", 3); !ok || row != "func Use() { lib.Call() }" || source.HasHead(prefix+".env") || source.HasHead(prefix+"private.go") {
		t.Fatalf("unexpected linked manifest %+v", source.Manifest())
	}
	if len(first.Request.ChangedFiles) != 0 || first.Request.Links[0].Head == "" {
		t.Fatal(first.Request)
	}
	edits := []report.ChangedLine{{Path: "lib.go", Line: 2}}
	for _, frozen := range []*Source{source, NewSource(prepare(grant))} {
		if got := frozen.Rank(t.Context(), edits); !slices.Equal(got, []string{prefix + "api.go:3 · caller Call"}) {
			t.Fatal(got)
		}
	}
	fixtureGit(t, dir, "add", "api.go")
	fixtureGit(t, dir, "commit", "-qm", "new contract")
	next := prepare(grant)
	if next.Request.Identity.ContextDigest == first.Request.Identity.ContextDigest {
		t.Fatal("linked revision did not change identity")
	}
	if got := NewSource(next).Rank(t.Context(), edits); len(got) > 0 {
		t.Fatal("stale caller", got)
	}
	if blocked := prepare(nil); NewSource(blocked).HasHead(prefix+"api.go") || blocked.Request.Links[0].Reason == "" {
		t.Fatal("revoked link remained readable")
	}
}
