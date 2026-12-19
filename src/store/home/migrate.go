package home

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// CheckoutKey identifies a resolved checkout across history and storage upgrades.
func CheckoutKey(root string) string {
	key := sha256.Sum256([]byte(root))
	return hex.EncodeToString(key[:8])
}

// GitHubDir lets status and down reach a service running the previous version.
func GitHubDir(base string) string {
	old := filepath.Join(base, "watch")
	if fi, err := os.Lstat(old); err == nil && fi.IsDir() {
		return old
	}
	return filepath.Join(base, "data", "github")
}

// CheckData keeps recursive housekeeping inside the operator's data directory.
func CheckData(base string) error {
	for _, dir := range []string{"data", "data/github", "data/cache", "data/recordings", "sessions"} {
		fi, err := os.Lstat(filepath.Join(base, dir))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return fmt.Errorf("expected directory at %s", dir)
		}
	}
	return nil
}

type move struct{ old, next string }

var layout = []move{{"rules.md", "AGENTS.md"}, {"cache", "data/cache"}, {"videos", "data/recordings"}, {"reviews", "sessions"}, {"watch", "data/github"}}

// Migrate preflights conflicts, then renames within the same home. Rekey Git
// histories before moving watch so interrupted upgrades can repeat that step.
func Migrate() error {
	base, err := Dir()
	if err != nil {
		return err
	}
	if err := CheckData(base); err != nil {
		return err
	}
	pending := false
	for _, m := range layout {
		if _, err := os.Lstat(filepath.Join(base, m.old)); !errors.Is(err, os.ErrNotExist) {
			pending = true
			break
		}
	}
	if !pending {
		return nil
	}
	root, err := filepath.EvalSymlinks(base)
	if err != nil {
		return err
	}
	userHome, _ := os.UserHomeDir()
	if root == "/" || root == filepath.Clean(userHome) {
		return errors.New("set DIFFUSE_HOME to a dedicated directory before migrating")
	}
	lock, err := os.Open(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another Diffuse operation is active, retry after it finishes")
	}
	var moves, folders []move
	sessions := "sessions"
	for _, m := range layout {
		info, err := os.Lstat(filepath.Join(root, m.old))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if (m.old == "rules.md" && !info.Mode().IsRegular()) || (m.old != "rules.md" && !info.IsDir()) {
			return fmt.Errorf("unexpected storage type for %s", m.old)
		}
		folders = append(folders, m)
		if m.old == "reviews" {
			sessions = m.old
			stores, err := os.ReadDir(filepath.Join(root, sessions))
			if err != nil {
				return err
			}
			for _, store := range stores {
				if !store.IsDir() {
					continue
				}
				dir, err := idleStore(filepath.Join(root, sessions, store.Name()))
				if err != nil {
					return err
				}
				defer dir.Close()
			}
		}
		if m.old == "watch" {
			service, err := os.Open(filepath.Join(root, m.old))
			if err != nil {
				return err
			}
			defer service.Close()
			if err := syscall.Flock(int(service.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
				return errors.New("stop automatic reviews with diffuse down before upgrading")
			}
			checkouts, err := os.ReadDir(filepath.Join(root, "watch", "git"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			for _, dir := range checkouts {
				if !dir.IsDir() {
					continue
				}
				key := func(where string) string {
					return filepath.Join(sessions, CheckoutKey(filepath.Join(root, where, "git", dir.Name())))
				}
				old := key(m.old)
				if _, err := os.Lstat(filepath.Join(root, old)); errors.Is(err, os.ErrNotExist) {
					continue
				} else if err != nil {
					return err
				}
				moves = append(moves, move{old, key(m.next)})
			}
		}
	}
	moves = append(moves, folders...)
	for _, m := range moves {
		if _, err := os.Lstat(filepath.Join(root, m.next)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cannot migrate %s to %s without overwriting data", m.old, m.next)
		}
	}
	for _, m := range moves {
		to := filepath.Join(root, m.next)
		if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(root, m.old), to); err != nil {
			return err
		}
	}
	return lock.Sync()
}

// idleStore holds the old writer lock through renaming. The old CLI releases
// that lock during inference, so a live running record also blocks migration.
func idleStore(path string) (*os.File, error) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*os.File, error) { dir.Close(); return nil, err }
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return fail(errors.New("history in use, retry after reviews finish"))
	}
	files, err := dir.ReadDir(-1)
	if err != nil {
		return fail(err)
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") || file.Name() == "feedback.json" {
			continue
		}
		f, err := OpenFile(filepath.Join(path, file.Name()), 4<<20)
		if err != nil {
			return fail(err)
		}
		var record struct {
			State string `json:"state"`
			PID   int    `json:"pid"`
		}
		err = json.UnmarshalRead(f, &record)
		f.Close()
		if err == nil && record.State == "running" && record.PID > 0 && !errors.Is(syscall.Kill(record.PID, 0), syscall.ESRCH) {
			return fail(errors.New("finish active reviews before upgrading history"))
		}
	}
	return dir, nil
}
