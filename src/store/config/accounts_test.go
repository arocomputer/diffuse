package config

import (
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
