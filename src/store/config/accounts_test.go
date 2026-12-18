package config

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
)

func TestConcurrentLoginsKeepBothAccounts(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_HOME", dir)
	done := make(chan error, 2)
	for _, id := range []string{"opencode", "opencode-go"} {
		s, err := (Settings{Provider: id}).Resolve()
		if err != nil {
			t.Fatal(err)
		}
		go func() { done <- s.SaveKey(id + "-fixture") }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	saved, err := readAccounts(filepath.Join(dir, "auth.json"))
	if err != nil || len(saved) != 2 || saved["opencode"].Key != "opencode-fixture" || saved["opencode-go"].Key != "opencode-go-fixture" {
		t.Fatal("lost or crossed credentials", err)
	}
}

func TestCorruptStoreCannotBeOverwritten(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_HOME", dir)
	s, err := (Settings{Provider: "openai"}).Resolve()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "auth.json")
	for _, raw := range []string{
		`{"openai":`,
		`{"openai":{"api_key":"one","api_key":"two"}}`,
		`{"openai":{"api_key":"one","custom":true}}`,
		`{"openai":{"api_key":"one","type":"api","key":"two"}}`,
		`{"openai":{"type":"api","key":"one","key":"two"}}`,
		`{"openai":{"type":"api","key":"one","refresh":"two"}}`,
		`{"openai":{"type":"other","key":"one"}}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveKey("fixture"); err != invalidAuth {
			t.Fatal("did not reject invalid credentials safely")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != raw {
			t.Fatal("damaged original file")
		}
	}
}

func TestNormalizeMixedAccounts(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_HOME", dir)
	path := filepath.Join(dir, "auth.json")
	const input = `{"openai":{"type":"api","key":"fixture"},"anthropic":{"api_key":"second"}}`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	saved, err := readAccounts(path)
	if err != nil || saved["openai"].Key != "fixture" {
		t.Fatal("lost old credential")
	}
	for range 2 {
		if err := MigrateKeys(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		var result map[string]map[string]string
		if err != nil || json.Unmarshal(data, &result) != nil || len(result) != 2 || len(result["openai"]) != 1 || result["openai"]["api_key"] != "fixture" || result["anthropic"]["api_key"] != "second" {
			t.Fatal("migration changed or lost a credential")
		}
	}
}
