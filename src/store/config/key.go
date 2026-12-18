package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/store/home"
)

const maxKeyBytes = 8192

// KeyPath binds a saved credential to a built-in destination. Presets that
// share an environment variable can still have different billing accounts.
func (s Settings) KeyPath() (string, error) {
	p, ok := Find(s.Provider)
	if !ok || p.Local || s.Endpoint != p.Endpoint || s.APIKeyEnv != p.KeyEnv {
		return "", nil
	}
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "auth-"+p.ID+".key"), nil
}

func private(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && info.Mode().Perm()&0077 == 0
}

func privateHome(path string) error {
	info, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !info.IsDir() || !private(info) {
		return errors.New("saved keys require a private Diffuse home owned by you (0700, no symlink)")
	}
	return nil
}

func validKey(key string) bool {
	if len(key) == 0 || len(key) > maxKeyBytes {
		return false
	}
	for i := range len(key) {
		if key[i] < 33 || key[i] > 126 {
			return false
		}
	}
	return true
}

// LoginPath checks the destination before the prompt and again before saving.
func (s Settings) LoginPath() (string, error) {
	path, err := s.KeyPath()
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", fmt.Errorf("use %s for this configuration", s.APIKeyEnv)
	}
	if err := privateHome(path); err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	for root := dir; ; root = filepath.Dir(root) {
		if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil {
			if root == dir || !ignoredKey(root, dir, filepath.Base(path)) {
				return "", errors.New("cannot verify that Git ignores the Diffuse directory and key. Keep DIFFUSE_HOME outside the checkout or ignore the entire directory and leave it untracked")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if root == filepath.Dir(root) {
			break
		}
	}
	return path, nil
}

// Git consults the index by default, so even a force-added key must fail.
func ignoredKey(root, dir, name string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, target := range []string{rel + "/", filepath.Join(rel, name)} {
		cmd := exec.CommandContext(ctx, "git", "--git-dir=.git", "--work-tree=.",
			"-c", "core.fsmonitor=false", "-c", "core.hooksPath="+os.DevNull,
			"check-ignore", "--quiet", "--", target)
		cmd.Dir = root
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0"}
		if cmd.Run() != nil {
			return false
		}
	}
	return true
}

// SaveKey replaces only the active preset's key, leaving config.toml untouched.
func (s Settings) SaveKey(key string) error {
	if !validKey(key) {
		return errors.New("expected one nonempty API key without spaces or control characters")
	}
	path, err := s.LoginPath()
	if err != nil {
		return err
	}
	return home.WriteFile(path, []byte(key))
}

// Credential returns the effective key and a safe description for doctor.
// An explicit environment value always takes precedence over local storage.
func (s Settings) Credential() (key, source string, err error) {
	if key = os.Getenv(s.APIKeyEnv); key != "" {
		if s.Provider == "opencode-go" && !validKey(key) {
			return "", "", fmt.Errorf("invalid %s value. Unset it to use a saved key", s.APIKeyEnv)
		}
		return key, s.APIKeyEnv + " is set", nil
	}
	missing := s.APIKeyEnv + " is not set"
	path, err := s.KeyPath()
	if err != nil {
		return "", "", err
	}
	if path == "" {
		return "", missing, nil
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return "", missing + "; run 'diffuse auth login' to save a key", nil
	} else if err != nil {
		return "", "", err
	}
	if err := privateHome(path); err != nil {
		return "", "", err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() || !private(info) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return "", "", errors.New("saved key must be a private regular file owned by you (0600, no links)")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKeyBytes+1))
	if err != nil {
		return "", "", err
	}
	if !validKey(string(data)) {
		return "", "", errors.New("invalid saved key; run 'diffuse auth login' to replace it")
	}
	return string(data), "saved key for " + s.Provider, nil
}

// ForgetKey removes the local copy even when an environment override is active.
func (s Settings) ForgetKey() error {
	path, err := s.KeyPath()
	if err != nil {
		return err
	}
	if path == "" {
		return errors.New("no saved key for this configuration")
	}
	if err := privateHome(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
