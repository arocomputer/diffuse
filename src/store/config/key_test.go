package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSaveKeyInIgnoredDotfilesDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".diffuse")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("DIFFUSE_HOME", "")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
		if err := cmd.Run(); err != nil {
			t.Fatal(args, err)
		}
	}
	git("init", "-q")
	s, err := (Settings{Provider: "opencode-go"}).Resolve()
	if err != nil {
		t.Fatal(err)
	}
	path, err := s.KeyPath()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(root, "missing"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(root, "empty-index"))
	if err := s.SaveKey("fixture"); err == nil {
		t.Fatal("accepted an unignored home")
	}
	ignore := filepath.Join(root, ".gitignore")
	if err := os.WriteFile(ignore, []byte("/.diffuse/auth.json\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveKey("fixture"); err == nil {
		t.Fatal("accepted an ignored key in an exposed directory")
	}
	if err := os.WriteFile(ignore, []byte("/alice/.diffuse/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFUSE_HOME", filepath.Join(root, ":alice", ".diffuse"))
	if err := s.SaveKey("fixture"); err == nil {
		t.Fatal("Git interpreted the leading colon as pathspec syntax")
	}
	t.Setenv("DIFFUSE_HOME", "")
	if err := os.WriteFile(ignore, []byte("/*\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveKey("fixture"); err != nil {
		t.Fatalf("ignored home: %v", err)
	}
	git("add", "-f", "--", ".diffuse/"+filepath.Base(path))
	if err := s.SaveKey("replacement"); err == nil {
		t.Fatal("overwrote a tracked key")
	}
	if saved, err := readAccounts(path); err != nil || saved[s.Provider].Key != "fixture" {
		t.Fatal("refused replacement changed existing file")
	}
}
