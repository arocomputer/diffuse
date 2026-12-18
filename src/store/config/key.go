package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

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

// SaveKey replaces only the active preset's key, leaving config.toml untouched.
func (s Settings) SaveKey(key string) error {
	path, err := s.KeyPath()
	if err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("use %s for this configuration", s.APIKeyEnv)
	}
	if !validKey(key) {
		return errors.New("expected one nonempty API key without spaces or control characters")
	}
	if err := privateHome(path); err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return errors.New("refusing to save a key in a Git checkout. Move DIFFUSE_HOME outside the repository")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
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
