package capture

import (
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestContextOnlyUsesBasePolicyAndAdmittedScopes(t *testing.T) {
	file := func(s string) File { return File{Mode: "100644", Content: []byte(s)} }
	files := map[string]File{
		"src/api/search.go": file("change"), "gen/a.go": file("generated"), "api.md": file("contract"),
		".env": file("private"), "other": file("unrelated"), policyFile: file(`{"exclude":[]}`),
	}
	base := map[string]File{
		policyFile:     file(`{"exclude":["gen/**"]}`),
		referencesFile: file(`{"files":[{"path":"api.md","scope":["src/**/*.go"]},{"path":".env"},{"path":"other","scope":["gen/**"]}]}`),
	}
	input := Snapshot{Request: report.Request{ChangedFiles: []string{"gen/a.go", "src/api/search.go"}}, BaseFiles: base, Files: files}
	out, _, err := Disclose(input, Policy{})
	if err != nil || len(out.Request.ContextFiles) != 1 || out.Request.ContextFiles[0].Path != "api.md" || out.Files["gen/a.go"].Content != nil {
		t.Fatal(out.Request, err)
	}
	for _, bad := range []string{`{"model":"bad"}`, `{"exclude":null}`, `{"exclude":[],"exclude":[]}`, `{"exclude":["../x"]}`, `{"experimental":{"codeMode":true}}`} {
		base[policyFile] = file(bad)
		if _, _, err := Disclose(input, Policy{}); err == nil {
			t.Fatal("accepted invalid policy", bad)
		}
	}
}
