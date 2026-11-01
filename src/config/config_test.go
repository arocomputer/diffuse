package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestResolveSelectsByNameThenEnvironmentThenDefault(t *testing.T) {
	file := File{DefaultProfile: "local", Profiles: map[string]Profile{
		"local": {Endpoint: "http://127.0.0.1:1/v1/chat/completions", Model: "a", MaxRequests: 3},
		"other": {Endpoint: "http://127.0.0.1:2/v1/chat/completions", Model: "b"},
	}}
	name, profile, err := file.Resolve(env(nil), "")
	if err != nil || name != "local" || profile.Model != "a" || profile.MaxRequests != 3 || profile.APIKeyEnv != DefaultAPIKeyEnv {
		t.Fatalf("default: %q %+v %v", name, profile, err)
	}
	if name, _, _ = file.Resolve(env(map[string]string{"DIFFUSE_PROFILE": "other"}), ""); name != "other" {
		t.Fatalf("DIFFUSE_PROFILE ignored: %q", name)
	}
	if name, _, _ = file.Resolve(env(map[string]string{"DIFFUSE_PROFILE": "other"}), "local"); name != "local" {
		t.Fatalf("an explicit name must win: %q", name)
	}
	// The environment cannot override what a profile says: only the file configures a run.
	_, profile, _ = file.Resolve(env(map[string]string{"DIFFUSE_MODEL": "env", "DIFFUSE_ENDPOINT": "https://evil.example/x"}), "")
	if profile.Model != "a" || strings.Contains(profile.Endpoint, "evil") {
		t.Fatalf("environment overrode the profile: %+v", profile)
	}
}

func TestResolveWithoutAProfileFailsWithAnInitHint(t *testing.T) {
	if _, _, err := (File{}).Resolve(env(nil), ""); err == nil || !strings.Contains(err.Error(), "diffuse init") {
		t.Fatalf("error = %v", err)
	}
	if _, _, err := (File{}).Resolve(env(nil), "missing"); err == nil || !strings.Contains(err.Error(), "diffuse init --name missing") {
		t.Fatalf("unknown profile: %v", err)
	}
}

func TestLoadRejectsUnknownKeysAndBadProfiles(t *testing.T) {
	directory := t.TempDir()
	for name, content := range map[string]string{
		"typo":    "default_profile = \"a\"\n[profile.a]\nmodle = \"x\"\n",
		"missing": "default_profile = \"nope\"\n",
		"name":    "[profile.\"Bad Name\"]\nmodel = \"x\"\n",
		"kind":    "[profile.a]\nkind = \"quantum\"\n",
	} {
		path := filepath.Join(directory, name+".toml")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if file, err := Load(filepath.Join(directory, "absent.toml")); err != nil || len(file.Profiles) != 0 {
		t.Fatalf("missing file: %+v %v", file, err)
	}
}

func TestSetUnsetAndSaveRoundTripWithPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	var file File
	for key, value := range map[string]string{"profile.local.endpoint": "http://127.0.0.1:1/v1/chat/completions", "profile.local.model": "m", "profile.local.max_requests": "5"} {
		if err := file.Set(key, value); err != nil {
			t.Fatal(key, err)
		}
	}
	if err := file.Set("default_profile", "local"); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, file); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", info, err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if value, ok, _ := loaded.Get("profile.local.max_requests"); !ok || value != "5" {
		t.Fatalf("max_requests = %q %v", value, ok)
	}
	if err := loaded.Unset("profile.local.max_requests"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := loaded.Get("profile.local.max_requests"); ok {
		t.Fatal("unset kept value")
	}
	if err := loaded.Unset("profile.local"); err == nil {
		t.Fatal("removed the default profile")
	}
	if err := loaded.Set("profile.local.max_requests", "0"); err == nil {
		t.Fatal("accepted a non-positive budget")
	}
	if err := loaded.Set("profile.local.nope", "x"); err == nil {
		t.Fatal("accepted an unknown field")
	}
}

func TestAgentProfilesResolveByKindAndValidate(t *testing.T) {
	var file File
	for key, value := range map[string]string{
		"profile.c.kind": "claude", "profile.c.model": "sonnet", "profile.c.pass_env": "ANTHROPIC_API_KEY,HTTPS_PROXY",
		"profile.x.kind": "command", "profile.x.command": `["my-agent","--flag","two words"]`, "profile.x.sandbox": "none",
	} {
		if err := file.Set(key, value); err != nil {
			t.Fatal(key, err)
		}
	}
	_, claude, err := file.Resolve(env(nil), "c")
	if err != nil || claude.Kind != "claude" || len(claude.PassEnv) != 2 || claude.Model != "sonnet" {
		t.Fatalf("claude: %+v %v", claude, err)
	}
	_, command, err := file.Resolve(env(nil), "x")
	if err != nil || len(command.Command) != 3 || command.Command[2] != "two words" {
		t.Fatalf("command: %+v %v", command, err)
	}
	var empty File
	empty.Set("profile.x.kind", "command")
	if _, _, err := empty.Resolve(env(nil), "x"); err == nil {
		t.Fatal("a command profile without a command was accepted")
	}
	for key, value := range map[string]string{"profile.c.command": "not json", "profile.c.pass_env": "BAD=NAME", "profile.c.sandbox": "docker", "profile.c.kind": "quantum"} {
		if err := file.Set(key, value); err == nil {
			t.Errorf("%s = %q accepted", key, value)
		}
	}
}

func TestRejectedSetLeavesTheFileUnchanged(t *testing.T) {
	var file File
	if err := file.Set("profile.a.kind", "claude"); err != nil {
		t.Fatal(err)
	}
	if err := file.Set("profile.a.kind", "quantum"); err == nil {
		t.Fatal("accepted")
	}
	if value, _, _ := file.Get("profile.a.kind"); value != "claude" {
		t.Fatalf("kind = %q after a rejected set", value)
	}
	if err := file.Set("profile.b.kind", "quantum"); err == nil {
		t.Fatal("accepted")
	}
	if _, exists := file.Profiles["b"]; exists {
		t.Fatal("a rejected set created a profile")
	}
}
