package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveFillsHostedDefaultsAndChecksWhatEachKindNeeds(t *testing.T) {
	if _, err := (Settings{}).Resolve(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("an empty config must say it is not set up: %v", err)
	}
	got, err := Settings{Kind: "anthropic", Model: "m"}.Resolve()
	if err != nil || got.Endpoint != "https://api.anthropic.com/v1/messages" || got.APIKeyEnv != "ANTHROPIC_API_KEY" {
		t.Fatalf("anthropic: %+v %v", got, err)
	}
	if got, err = (Settings{Kind: "api", Endpoint: "http://127.0.0.1:1/v1/chat/completions", Model: "m"}).Resolve(); err != nil || got.APIKeyEnv != DefaultAPIKeyEnv {
		t.Fatalf("api: %+v %v", got, err)
	}
	for name, s := range map[string]Settings{
		"api without a model":       {Kind: "api", Endpoint: "http://127.0.0.1:1/x"},
		"api without an endpoint":   {Kind: "api", Model: "m"},
		"anthropic without a model": {Kind: "anthropic"},
		"agent with an endpoint":    {Kind: "claude", Endpoint: "https://x.example/chat"},
	} {
		if _, err := s.Resolve(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := (Settings{Kind: "claude"}).Resolve(); err != nil {
		t.Fatalf("an agent needs nothing else: %v", err)
	}
}

func TestLoadIsStrictAndExplainsTheOldFormat(t *testing.T) {
	for name, content := range map[string]string{
		"typo":    "kind = \"api\"\nmodle = \"x\"\n",
		"kind":    "kind = \"quantum\"\n",
		"sandbox": "kind = \"claude\"\nsandbox = \"docker\"\n",
		"env":     "kind = \"claude\"\npass_env = [\"A=B\"]\n",
	} {
		if _, err := Load(write(t, content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Load(write(t, "default_profile = \"a\"\n[profile.a]\nkind = \"claude\"\n")); err == nil || !strings.Contains(err.Error(), "old profile format") {
		t.Fatalf("an old config should say how to fix it: %v", err)
	}
	if s, err := Load(filepath.Join(t.TempDir(), "absent.toml")); err != nil || s.Kind != "" {
		t.Fatalf("a missing file is empty settings: %+v %v", s, err)
	}
}

func TestSaveRoundTripsWithPrivatePermissionsAndRefusesInvalidSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	want := Settings{Kind: "api", Endpoint: "http://127.0.0.1:1/v1/chat/completions", Model: "m", PassEnv: []string{"HTTPS_PROXY"}, MaxRequests: 5}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", info, err)
	}
	got, err := Load(path)
	if err != nil || got.Model != "m" || got.MaxRequests != 5 || len(got.PassEnv) != 1 {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if err := Save(path, Settings{Kind: "quantum"}); err == nil {
		t.Fatal("saved an invalid kind")
	}
	if again, _ := Load(path); again.Model != "m" {
		t.Fatal("a refused save must leave the previous file alone")
	}
}
