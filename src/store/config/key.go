package config

import (
	"context"
	"errors"
	"fmt"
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
	if !ok || p.Local || p.ID == Claude || s.Endpoint != p.Endpoint || s.APIKeyEnv != p.KeyEnv {
		return "", nil
	}
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "auth.json"), nil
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

// ValidKey checks a single header value before sending or saving it.
func ValidKey(key string) bool {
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
	path, err = writablePath(path)
	if err != nil {
		return "", err
	}
	if s.Provider == ChatGPT {
		return path, nil
	}
	if _, err := os.Lstat(legacyPath(path, s.Provider)); err == nil {
		return "", migrateFirst
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, err := readAccounts(path); err != nil {
		return "", err
	}
	return path, nil
}

func writablePath(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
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
			"check-ignore", "--quiet", "--", "./"+target)
		cmd.Dir = root
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0"}
		if cmd.Run() != nil {
			return false
		}
	}
	return true
}

// SaveKey updates only the selected preset, leaving the reviewer unchanged.
func (s Settings) SaveKey(key string) error {
	if !ValidKey(key) {
		return errors.New("expected one nonempty API key without spaces or control characters")
	}
	return s.updateKey(key)
}

// ForgetKey removes the saved key even when the environment overrides it.
func (s Settings) ForgetKey() error {
	return s.updateKey("")
}

func (s Settings) updateKey(key string) error {
	if s.Provider == ChatGPT {
		return errors.New("ChatGPT requires browser sign-in")
	}
	path, err := s.LoginPath()
	if err != nil {
		return err
	}
	return updateAccounts(path, func(saved accounts) error {
		if key == "" {
			delete(saved, s.Provider)
		} else {
			saved[s.Provider] = account{Key: key}
		}
		return nil
	})
}

// Credential returns the effective key and a safe description for doctor.
// API key environment variables take precedence over saved API keys.
func (s Settings) Credential() (key, source string, err error) {
	if s.Provider == ChatGPT {
		return s.planCredential()
	}
	if s.Provider == Claude {
		return "", "your Claude Code sign-in", nil
	}
	if key = os.Getenv(s.APIKeyEnv); key != "" {
		if s.Provider == "opencode-go" && !ValidKey(key) {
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
	saved, err := readAccounts(path)
	if err != nil {
		return "", "", err
	}
	if key = saved[s.Provider].Key; key != "" {
		return key, "saved key for " + s.Provider, nil
	}
	if _, err := os.Lstat(legacyPath(path, s.Provider)); err == nil {
		return "", "", migrateFirst
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	return "", missing + "; run 'diffuse login " + s.Provider + "' to save a key", nil
}
