// Package home is where ~/.diffuse is and how files are written there: Dir locates the
// directory (DIFFUSE_HOME overrides it) and WriteFile replaces a file in it atomically
// with private permissions for configuration and review history.
package home

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir returns DIFFUSE_HOME, or ~/.diffuse. The path must be absolute.
func Dir() (string, error) {
	dir := os.Getenv("DIFFUSE_HOME")
	if dir == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot locate the home directory; set DIFFUSE_HOME")
		}
		dir = filepath.Join(user, ".diffuse")
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("DIFFUSE_HOME must be an absolute path")
	}
	return filepath.Clean(dir), nil
}

// WriteFile atomically replaces name with data, creating parent directories 0700
// and the file 0600. A reader sees either the old or the new content, never a mix.
func WriteFile(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	suffix := filepath.Ext(name)
	if filepath.Base(name) == "auth.json" {
		suffix = ".key"
	}
	temporary, err := os.CreateTemp(dir, ".write-*"+suffix)
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), name)
}
