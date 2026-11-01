// Package install places a pinned agent release in its own directory.
package install

import (
	"os"
	"path/filepath"
	"strings"
)

// Installed returns the version recorded in dir's VERSION marker, or "" when there is
// none. The marker means the install is complete; nothing checks the files behind it.
func Installed(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// Install places version's program and the helper it needs in dir and records the
// version.
func Install(dir, version string, program, helper []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "agent"), program, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "VERSION"), []byte(version+"\n"), 0o644); err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "agent-helper"), helper, 0o755)
}

// Ensure installs version unless it is already installed.
func Ensure(dir, version string, program, helper []byte) error {
	if Installed(dir) == version {
		return nil
	}
	return Install(dir, version, program, helper)
}

// writeFile replaces path with data in one rename, so a reader never sees half a file.
func writeFile(path string, data []byte, mode os.FileMode) error {
	temporary := path + ".partial"
	if err := os.WriteFile(temporary, data, mode); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}
