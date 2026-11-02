package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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

func TestEveryConfigShapeLoadsAndResolvesFromTheProviderTable(t *testing.T) {
	if _, err := (Settings{}).Resolve(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("an empty config must say it is not set up: %v", err)
	}
	for name, test := range map[string]struct {
		file                              string
		protocol, endpoint, keyEnv, model string
	}{
		"a preset with its defaults":    {"kind = \"diffuse\"\nprovider = \"openrouter\"\n", "chat", "https://openrouter.ai/api/v1/chat/completions", "OPENROUTER_API_KEY", "anthropic/claude-sonnet-5.5"},
		"a preset, model and key named": {"kind = \"diffuse\"\nprovider = \"anthropic\"\nmodel = \"m\"\napi_key_env = \"MY_KEY\"\n", "messages", "https://api.anthropic.com/v1/messages", "MY_KEY", "m"},
		"a local server with a model":   {"kind = \"diffuse\"\nprovider = \"ollama\"\nmodel = \"qwen\"\n", "chat", "http://127.0.0.1:11434/v1/chat/completions", DefaultAPIKeyEnv, "qwen"},
		"a custom URL":                  {"kind = \"diffuse\"\nprovider = \"custom\"\nendpoint = \"http://127.0.0.1:8000/v1/chat/completions\"\nmodel = \"my-model\"\n", "chat", "http://127.0.0.1:8000/v1/chat/completions", DefaultAPIKeyEnv, "my-model"},
	} {
		loaded, err := Load(write(t, test.file))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := loaded.Resolve()
		if err != nil || got.Protocol != test.protocol || got.Endpoint != test.endpoint || got.APIKeyEnv != test.keyEnv || got.Model != test.model {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	for _, file := range []string{"kind = \"claude\"\n", "kind = \"codex\"\nsandbox = \"none\"\nexecutable = \"/opt/codex\"\npass_env = [\"HTTPS_PROXY\"]\nverify = true\n"} {
		loaded, err := Load(write(t, file))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := loaded.Resolve(); err != nil || got.Protocol != "" || got.Endpoint != "" || got.Verify != strings.Contains(file, "verify") {
			t.Fatalf("an agent needs nothing else: %+v %v", got, err)
		}
	}
}

func TestInvalidCombinationsAreRejected(t *testing.T) {
	for name, s := range map[string]Settings{
		"diffuse without a provider":     {Kind: "diffuse", Model: "m"},
		"an unknown provider":            {Kind: "diffuse", Provider: "quantum", Model: "m"},
		"a provider on an agent":         {Kind: "claude", Provider: "openai"},
		"an endpoint on an agent":        {Kind: "claude", Endpoint: "https://x.example/chat"},
		"an endpoint on a preset":        {Kind: "diffuse", Provider: "openai", Endpoint: "https://x.example/chat"},
		"an executable on diffuse":       {Kind: "diffuse", Provider: "openai", Executable: "/bin/x"},
		"a sandbox on diffuse":           {Kind: "diffuse", Provider: "openai", Sandbox: "none"},
		"custom without an endpoint":     {Kind: "diffuse", Provider: "custom", Model: "m"},
		"custom without a model":         {Kind: "diffuse", Provider: "custom", Endpoint: "http://127.0.0.1:1/x"},
		"a local server without a model": {Kind: "diffuse", Provider: "ollama"},
	} {
		if _, err := s.Resolve(); err == nil {
			t.Errorf("%s: resolved", name)
		}
		if err := Save(filepath.Join(t.TempDir(), "config.toml"), s); err == nil && s.Model != "" {
			t.Errorf("%s: saved", name)
		}
	}
}

func TestLoadIsStrictAndExplainsTheOldFormat(t *testing.T) {
	for name, content := range map[string]string{
		"typo":     "kind = \"diffuse\"\nprovider = \"openai\"\nmodle = \"x\"\n",
		"kind":     "kind = \"quantum\"\n",
		"protocol": "kind = \"diffuse\"\nprovider = \"openai\"\nprotocol = \"chat\"\n",
		"sandbox":  "kind = \"claude\"\nsandbox = \"docker\"\n",
		"env":      "kind = \"claude\"\npass_env = [\"A=B\"]\n",
	} {
		if _, err := Load(write(t, content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Load(write(t, "default_profile = \"a\"\n[profile.a]\nkind = \"claude\"\n")); err == nil || !strings.Contains(err.Error(), "old profile format") || !strings.Contains(err.Error(), "diffuse setup") {
		t.Fatalf("an old config should say how to fix it: %v", err)
	}
	for _, old := range []string{"kind = \"api\"\nendpoint = \"https://x.example/v1/chat/completions\"\nmodel = \"m\"\n", "kind = \"anthropic\"\nmodel = \"m\"\n"} {
		if _, err := Load(write(t, old)); err == nil || !strings.Contains(err.Error(), "old kind") || !strings.Contains(err.Error(), "run 'diffuse setup'") {
			t.Fatalf("an old kind should say how to fix it: %v", err)
		}
	}
	if s, err := Load(filepath.Join(t.TempDir(), "absent.toml")); err != nil || s.Kind != "" {
		t.Fatalf("a missing file is empty settings: %+v %v", s, err)
	}
}

func TestSaveRoundTripsWithPrivatePermissionsAndRefusesInvalidSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	want := Settings{Kind: "codex", Model: "m", PassEnv: []string{"HTTPS_PROXY"}, Timeout: "5m"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", info, err)
	}
	got, err := Load(path)
	if err != nil || got.Model != "m" || got.Timeout != "5m" || len(got.PassEnv) != 1 {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if err := Save(path, Settings{Kind: "quantum"}); err == nil {
		t.Fatal("saved an invalid kind")
	}
	if again, _ := Load(path); again.Model != "m" {
		t.Fatal("a refused save must leave the previous file alone")
	}
}

// TestSaveWritesOnlyWhatWasChosen pins that unset fields, budgets included, stay out of
// the file, and that loading it back gives the same settings.
func TestSaveWritesOnlyWhatWasChosen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := Settings{Kind: "diffuse", Provider: "anthropic", Model: "m"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "kind = \"diffuse\"\nprovider = \"anthropic\"\nmodel = \"m\"\n" {
		t.Fatalf("wrote %q %v", data, err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: %+v %v", got, err)
	}
}

// A config written before the budgets were retired still loads; the keys are ignored.
func TestRetiredBudgetKeysAreIgnored(t *testing.T) {
	s, err := Load(write(t, "kind = \"diffuse\"\nprovider = \"openrouter\"\nmax_requests = 12\nmax_tool_calls = 9\n"))
	if err != nil || s.Kind != "diffuse" {
		t.Fatalf("settings %+v, err %v", s, err)
	}
	if _, err := Load(write(t, "kind = \"diffuse\"\nprovider = \"openrouter\"\nmax_request = 12\n")); err == nil || !strings.Contains(err.Error(), "unknown setting max_request") {
		t.Fatalf("a typo must still be refused: %v", err)
	}
}
