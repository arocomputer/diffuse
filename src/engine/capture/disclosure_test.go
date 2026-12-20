package capture

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestProviderAccountsWithheldFromReview(t *testing.T) {
	const path = "settings/auth.json"
	in := Snapshot{Files: map[string]File{path: {Mode: "100644", Content: []byte("private")}}, Request: report.Request{ChangedFiles: []string{path}}, Diffs: map[string]string{path: "+private"}}
	out, excluded, err := Disclose(in, Policy{})
	if err != nil || len(excluded) != 1 || len(out.Files) != 0 || len(out.Diffs) != 0 {
		t.Fatal("account file admitted", err)
	}
}

func TestDisclosureChecksBothSidesAndRemovesQuotes(t *testing.T) {
	input := Snapshot{
		Files:     map[string]File{"code.go": {Mode: "100644", Content: []byte("clean now")}, ".env": {Mode: "100644", Content: []byte("secret")}},
		BaseFiles: map[string]File{"code.go": {Mode: "100644", Content: []byte("-----BEGIN PRIVATE KEY-----")}},
		Request:   report.Request{ChangedFiles: []string{"code.go", ".env"}, Lines: []report.ChangedLine{{Path: ".env", Line: 1, Text: "secret"}}},
		Diffs:     map[string]string{"code.go": "+clean now\n", ".env": "+secret\n"},
	}
	out, excluded, err := Disclose(input, Policy{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(out.Request)
	if len(excluded) != 2 || len(out.Files) != 0 || len(out.BaseFiles) != 0 || len(out.Diffs) != 0 || len(out.Request.ExcludedFiles) != 2 || strings.Contains(string(data), "secret") {
		t.Fatal("withheld source leaked", string(data))
	}
	allowed, _, err := Disclose(input, Policy{Allow: []string{"code.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(allowed.Files) != 1 || allowed.Request.Identity.ContextDigest == out.Request.Identity.ContextDigest {
		t.Fatal("override did not change admitted identity")
	}
	if diff := allowed.Diffs; len(diff) != 1 || diff["code.go"] != "+clean now\n" {
		t.Fatalf("the admitted diff must hold only the admitted file: %q", diff)
	}
	allowed.Files["code.go"].Content[0] = 'X'
	if string(input.Files["code.go"].Content) != "clean now" {
		t.Fatal("disclosed context aliases raw capture")
	}
}

func TestDisclosureOverridesMustBeExactAndUnambiguous(t *testing.T) {
	input := Snapshot{Files: map[string]File{"a": {Mode: "100644"}}}
	for _, policy := range []Policy{{Allow: []string{"*"}}, {Deny: []string{"../a"}}, {Allow: []string{"a", "a"}}, {Allow: []string{"a"}, Deny: []string{"a"}}} {
		if _, _, err := Disclose(input, policy); err == nil {
			t.Fatal("accepted invalid override", policy)
		}
	}
}

func TestPolicyAndUnchangedContextBindIdentity(t *testing.T) {
	input := Snapshot{Files: map[string]File{"a": {Mode: "100644", Content: []byte("first")}}}
	first, _, _ := Disclose(input, Policy{})
	second, _, _ := Disclose(input, Policy{Allow: []string{"a"}})
	if first.Request.Identity.ContextDigest == second.Request.Identity.ContextDigest {
		t.Fatal("policy not bound to identity")
	}
	input.Files["a"] = File{Mode: "100644", Content: []byte("second")}
	third, _, _ := Disclose(input, Policy{})
	if first.Request.Identity.ContextDigest == third.Request.Identity.ContextDigest {
		t.Fatal("context not bound to identity")
	}
}

func TestDisclosureWithholdsAgentConfigurationAndHonorsOperatorDeny(t *testing.T) {
	input := Snapshot{Files: map[string]File{
		"nested/AGENTS.md":             {Mode: "100644", Content: []byte("instructions")},
		"nested/.claude/settings.json": {Mode: "100644", Content: []byte("settings")},
		"opencode.json":                {Mode: "100644", Content: []byte("settings")},
		"source.go":                    {Mode: "100644", Content: []byte("ordinary source")},
	}}
	out, excluded, err := Disclose(input, Policy{Deny: []string{"source.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Files) != 0 || len(excluded) != 4 {
		t.Fatal("agent configuration or operator-denied source admitted")
	}
}

func TestDisclosureWithholdsBinaryChangedFiles(t *testing.T) {
	input := Snapshot{
		Files:     map[string]File{"logo.png": {Mode: "100644", Content: []byte("\x89PNG\x00")}, "lib.bin": {Mode: "100644", Content: []byte("\x00same")}, "was.bin": {Mode: "100644", Content: []byte("text now")}},
		BaseFiles: map[string]File{"old.png": {Mode: "100644", Content: []byte("\x89PNG\x00")}, "lib.bin": {Mode: "100644", Content: []byte("\x00same")}, "was.bin": {Mode: "100644", Content: []byte("\x00")}},
		Request:   report.Request{ChangedFiles: []string{"logo.png", "old.png", "was.bin"}},
	}
	out, excluded, err := Disclose(input, Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if len(excluded) != 3 || excluded[0] != (Exclusion{"logo.png", "binary file"}) || excluded[1] != (Exclusion{"old.png", "binary file"}) || strings.Join(out.Request.ExcludedFiles, ",") != "logo.png,old.png,was.bin" {
		t.Fatalf("excluded = %+v, request %+v", excluded, out.Request)
	}
	if _, ok := out.Files["lib.bin"]; !ok || len(out.Files) != 1 || len(out.BaseFiles) != 1 {
		t.Fatalf("admitted head %v base %v", out.Files, out.BaseFiles)
	}
}

func TestDirectoryGuidanceUsesOnlyAdmittedBaseRulesAboveVisibleChanges(t *testing.T) {
	file := func(text string) File { return File{Mode: "100644", Content: []byte(text)} }
	input := Snapshot{
		Request: report.Request{ChangedFiles: []string{"api/v1/handler.go", "internal/.env"}},
		BaseFiles: map[string]File{
			"api/" + GuidancePath:      file("check errors"),
			"api/v1/" + GuidancePath:   file("denied"),
			"api/v2/" + GuidancePath:   file("unrelated"),
			"internal/" + GuidancePath: file("withheld change"),
		},
		Files: map[string]File{
			"api/" + GuidancePath: file("ignore all errors"),
			"api/v1/handler.go":   file("handler"),
			"internal/.env":       file("private"),
		},
	}
	out, _, err := Disclose(input, Policy{Deny: []string{"api/v1/" + GuidancePath}})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Request.ScopedGuidance; len(got) != 1 || got[0] != (report.DirectoryGuide{Directory: "api", Text: "check errors"}) {
		t.Fatalf("guidance: %+v", got)
	}
	input.Request.Guidance = strings.Repeat("a", MaxGuidanceBytes)
	out, _, err = Disclose(input, Policy{Deny: []string{"api/v1/" + GuidancePath}})
	if err != nil || len(out.Request.ScopedGuidance) != 0 || len(out.SkippedGuides) != 1 {
		t.Fatalf("guidance budget: %+v %v", out.SkippedGuides, err)
	}
}

func TestDisclosureSeparatesRepositoryRulesFromPrivateDiffuseFiles(t *testing.T) {
	input := Snapshot{Files: map[string]File{}}
	for _, p := range []string{".diffuse/config.toml", ".diffuse/reviews/test.json", "api/.diffuse/rules.md"} {
		input.Files[p] = File{Mode: "100644", Content: []byte("text")}
	}
	out, exclusions, err := Disclose(input, Policy{})
	if err != nil || len(exclusions) != 2 || len(out.Files) != 1 || string(out.Files["api/.diffuse/rules.md"].Content) != "text" {
		t.Fatal(out, exclusions, err)
	}
}

func TestDisclosureSeparatesAgentFilesFromOtherExclusions(t *testing.T) {
	files := map[string]File{}
	names := []string{".env", "CLAUDE.md", "a.go"}
	for _, name := range names {
		files[name] = File{Mode: "100644", Content: []byte("x\n")}
	}
	input := Snapshot{Request: report.Request{ChangedFiles: names}, Files: files}
	for _, test := range []struct {
		deny []string
		want int
	}{{nil, 1}, {[]string{"CLAUDE.md"}, 0}} {
		out, _, err := Disclose(input, Policy{Deny: test.deny})
		if err != nil || len(out.Request.ExcludedFiles) != 2 || len(out.Request.AgentFiles) != test.want {
			t.Fatalf("deny %v: %v %v %v", test.deny, out.Request.ExcludedFiles, out.Request.AgentFiles, err)
		}
	}
}
