package workspace

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
)

func TestDisclosureChecksBothSidesAndRemovesQuotes(t *testing.T) {
	input := Snapshot{
		Files:     map[string]File{"code.go": {Mode: "100644", Content: []byte("clean now")}, ".env": {Mode: "100644", Content: []byte("secret")}},
		BaseFiles: map[string]File{"code.go": {Mode: "100644", Content: []byte("-----BEGIN PRIVATE KEY-----")}},
		Request:   core.ReviewRequest{ChangedFiles: []string{"code.go", ".env"}, Lines: []core.ChangedLine{{Path: ".env", Line: 1, Text: "secret"}}},
	}
	out, excluded, err := Disclose(input, Policy{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(out.Request)
	if len(excluded) != 2 || len(out.Files) != 0 || len(out.BaseFiles) != 0 || len(out.Request.ExcludedFiles) != 2 || strings.Contains(string(data), "secret") {
		t.Fatal("withheld source leaked", string(data))
	}
	allowed, _, err := Disclose(input, Policy{Allow: []string{"code.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(allowed.Files) != 1 || allowed.Request.Identity.ContextDigest == out.Request.Identity.ContextDigest {
		t.Fatal("override did not change admitted identity")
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
