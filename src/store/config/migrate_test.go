package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMigrationPreservesResolvedDestinations(t *testing.T) {
	for _, input := range []string{
		"provider='openai'",
		"provider='custom'\nendpoint='http://127.0.0.1:8000/v1/chat/completions'\nmodel='team/model'\napi_key_env='TEAM_KEY'",
		"provider='openrouter'\nmodel='team/model'\nmodels=['openai/gpt']\n[review_models]\nauto=true\ndeep='openai/other'\nverification='anthropic/check'\nalternates=['openai/a','openai/b']",
	} {
		old := write(t, input)
		t.Setenv("DIFFUSE_HOME", filepath.Dir(old))
		before, err := Current()
		if err != nil {
			t.Fatal(err)
		}
		path, _ := Path()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("preview migrated settings")
		}
		if err := MigrateSettings(); err != nil {
			t.Fatal(err)
		}
		after, err := Current()
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatal("migration changed effective settings", err)
		}
		data, err := os.ReadFile(old)
		if err != nil || string(data) != input {
			t.Fatal("missing original")
		}
		for _, bad := range []string{`{"model":"openai/m","model":"openai/b"}`, `{"model":"openai/m","review":{"Auto":true}}`, `{"model":"openai/m","timeout":null}`} {
			if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Current(); err == nil {
				t.Fatal("invalid JSON fell back to TOML")
			}
		}
	}
}

func TestAccountMigrationRecoversAfterVerification(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_HOME", dir)
	old := filepath.Join(dir, "chatgpt.key")
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(path, []byte(`{"openai":{"api_key":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := os.WriteFile(old, []byte(`{"host":"fixture"}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := MigrateAccounts(); err != nil {
			t.Fatal(err)
		}
		a, err := readAccounts(path)
		if err != nil || a["openai"].Key != "fixture" || a[ChatGPT].Session.Host != "fixture" {
			t.Fatal("lost account")
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Fatal("legacy copy retained")
		}
	}
	if err := os.WriteFile(old, []byte(`{"host":"other"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MigrateAccounts(); err == nil {
		t.Fatal("conflicting registrations merged")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("lost conflicting registration")
	}
}
