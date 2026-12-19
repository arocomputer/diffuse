package home

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMigrationResumesWithoutSplittingGitHubHistory(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DIFFUSE_HOME", base)
	dir, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "watch", "git", "17")
	next := filepath.Join(dir, "data", "github", "git", "17")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"watch/jobs/17-5.json", "watch/machine.key", "reviews/" + CheckoutKey(old) + "/feedback.json", "reviews/local/log", "videos/clip", "rules.md"} {
		if err := WriteFile(filepath.Join(dir, path), []byte("fixture")); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := os.Open(filepath.Join(dir, "watch"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(); err == nil {
		t.Fatal("moved active service")
	}
	lock.Close()
	if err := os.Rename(filepath.Join(dir, "reviews"), filepath.Join(dir, "sessions")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"data/github/jobs/17-5.json", "data/github/machine.key", "sessions/" + CheckoutKey(next) + "/feedback.json", "sessions/local/log", "data/recordings/clip", "AGENTS.md"} {
		if data, err := ReadFile(filepath.Join(dir, path), 50); err != nil || string(data) != "fixture" {
			t.Fatal(path, err)
		}
	}
}
