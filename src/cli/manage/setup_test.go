package manage

import (
	"bytes"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
)

// isolatedHome points configuration at an empty directory and clears overrides so a
// developer's real ~/.diffuse or environment never changes a test.
func isolatedHome(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	t.Setenv("DIFFUSE_HOME", directory)
	// Tests never prompt, even when run from a terminal.
	previous := term.Interactive
	term.Interactive = func() bool { return false }
	t.Cleanup(func() { term.Interactive = previous })
	for _, name := range []string{"DIFFUSE_API_KEY"} {
		t.Setenv(name, "")
	}
	return directory
}

func invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := Run(args, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}

func TestSetupWritesTheDiffuseReviewerWithoutPrompting(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	code, out, diagnostic := invoke(t, "setup", "--provider", "anthropic", "--model", "some-model")
	if code != 0 || !strings.Contains(out, "ok Ready  diffuse · anthropic · model some-model") || !strings.Contains(out, "warn ANTHROPIC_API_KEY is not set") || !strings.Contains(out, "diffuse review --dry-run") {
		t.Fatalf("anthropic: %d %q %q", code, out, diagnostic)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, err := harness.Open(); err != nil || client.Profile().Adapter != "messages-v1" {
		t.Fatalf("the written profile must be usable: %v", err)
	}
	if code, out, _ := invoke(t, "setup", "--provider", "custom", "--endpoint", "http://127.0.0.1:9/v1/chat/completions", "--model", "local"); code != 0 || !strings.Contains(out, "ok Ready  diffuse · custom · http://127.0.0.1:9/v1/chat/completions · model local") {
		t.Fatalf("custom provider: %d %s", code, out)
	}
	if profile, _ := config.Current(); profile.Provider != "custom" || profile.Endpoint != "http://127.0.0.1:9/v1/chat/completions" {
		t.Fatalf("setup must replace the previous reviewer: %+v", profile)
	}
}

func TestEveryProviderPresetSetsUpWithItsOwnEndpointKeyAndDefaultModel(t *testing.T) {
	for _, preset := range config.All() {
		isolatedHome(t)
		args := []string{"setup", "--provider", preset.ID}
		if preset.Model == "" {
			args = append(args, "--model", "local-model")
		}
		if code, out, diagnostic := invoke(t, args...); code != 0 {
			t.Fatalf("%s: %d %s %s", preset.ID, code, out, diagnostic)
		}
		profile, err := config.Current()
		if err != nil {
			t.Fatalf("%s: %v", preset.ID, err)
		}
		if profile.Provider != preset.ID || profile.Protocol != preset.Protocol || profile.Endpoint != preset.Endpoint || (preset.Model != "" && profile.Model != preset.Model) || (preset.KeyEnv != "" && profile.APIKeyEnv != preset.KeyEnv) {
			t.Errorf("%s: profile %+v does not match its preset %+v", preset.ID, profile, preset)
		}
	}
}

func TestSetupRejectsIncompleteOrUnknownChoicesWithoutWriting(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{
		{},
		{"--provider", "quantum"},
		{"--provider", "ollama"},
		{"--provider", "custom", "--model", "m"},
		{"--provider", "custom", "--endpoint", "http://127.0.0.1:9/x"},
		{"--provider", "custom", "--endpoint", "http://unsafe.example/x", "--model", "m"},
		{"--provider", "openai", "--endpoint", "http://127.0.0.1:9/x"},
		{"stray"},
	} {
		if code, _, _ := invoke(t, append([]string{"setup"}, args...)...); code != 2 {
			t.Errorf("setup %v: exit %d, want 2", args, code)
		}
	}
	path, _ := config.Path()
	if _, err := config.Current(); err == nil {
		t.Fatalf("a rejected setup left a reviewer behind (config at %s)", path)
	}
}

func TestHostedReviewersNeedTheirKeyAndALocalServerDoesNot(t *testing.T) {
	isolatedHome(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	if code, _, diagnostic := invoke(t, "setup", "--provider", "anthropic", "--model", "some-model"); code != 0 {
		t.Fatalf("anthropic setup: %d %s", code, diagnostic)
	}
	if _, err := harness.Open(); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY is not set") {
		t.Fatalf("a missing key must fail before capture: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	if client, err := harness.Open(); err != nil || client.Profile().Model != "some-model" || client.Profile().Endpoint != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("anthropic: %+v %v", client, err)
	}
	// A hosted OpenAI-style provider chosen through setup needs its key too...
	if code, _, _ := invoke(t, "setup", "--provider", "openai"); code != 0 {
		t.Fatal("setup --provider openai failed")
	}
	if _, err := harness.Open(); err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY is not set") {
		t.Fatalf("a hosted provider without a key must fail early: %v", err)
	}
	// ...but a local server on a loopback address does not.
	if code, _, _ := invoke(t, "setup", "--provider", "ollama", "--model", "qwen"); code != 0 {
		t.Fatal("setup --provider ollama failed")
	}
	if client, err := harness.Open(); err != nil || client.Profile().Endpoint != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Fatalf("ollama: %+v %v", client, err)
	}
}
