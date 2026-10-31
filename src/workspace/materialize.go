package workspace

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Materialized owns a private captured-source directory. It is not a sandbox;
// callers must isolate agent processes from the original checkout and host.
// Methods must not be called concurrently with Close or an untrusted writer.
type Materialized struct {
	directory string
	expected  map[string]string
}

// Materialize writes only supplied captured bytes, never a checkout or .git.
// The parent is operator-controlled. Files are non-executable and owner-read-only.
func Materialize(parent string, snapshot Snapshot) (*Materialized, error) {
	directory, err := os.MkdirTemp(parent, "diffuse-source-")
	if err != nil {
		return nil, err
	}
	m := &Materialized{directory: directory, expected: map[string]string{}}
	ok := false
	defer func() {
		if !ok {
			m.Close()
		}
	}()
	for i, files := range []map[string]File{snapshot.BaseFiles, snapshot.Files} {
		side := "base"
		if i == 1 {
			side = "head"
		}
		if err := os.Mkdir(filepath.Join(directory, side), 0700); err != nil {
			return nil, err
		}
		for name, file := range files {
			if !safePath(name) || (file.Mode != "100644" && file.Mode != "100755") {
				return nil, fmt.Errorf("unsafe materialization entry")
			}
			relative := side + "/" + name
			destination := filepath.Join(directory, relative)
			if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
				return nil, err
			}
			f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
			if err != nil {
				return nil, err
			}
			_, writeErr := f.Write(file.Content)
			closeErr := f.Close()
			if writeErr != nil {
				return nil, writeErr
			}
			if closeErr != nil {
				return nil, closeErr
			}
			m.expected[relative] = digest(map[string]File{name: file})
		}
	}
	if err := m.Verify(snapshot); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}

// Directory returns the owned artifact path, never the original checkout.
func (m *Materialized) Directory() string { return m.directory }

// Verify detects missing, extra, replaced or modified source, including modes.
// It is a lifecycle integrity check, not protection against concurrent attackers.
func (m *Materialized) Verify(snapshot Snapshot) error {
	if m.directory == "" {
		return fmt.Errorf("workspace is closed")
	}
	seen := 0
	directories := map[string]bool{".": true, "base": true, "head": true}
	for name := range m.expected {
		for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
			directories[parent] = true
		}
	}
	err := filepath.WalkDir(m.directory, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(m.directory, name)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if info.Mode().Perm() != 0700 || !directories[relative] {
				return fmt.Errorf("workspace directory changed")
			}
			return nil
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0400 {
			return fmt.Errorf("workspace entry mode changed")
		}
		expected, ok := m.expected[relative]
		if !ok {
			return fmt.Errorf("unexpected workspace entry")
		}
		side, source := "base", snapshot.BaseFiles
		if len(relative) >= 5 && relative[:5] == "head/" {
			side, source = "head", snapshot.Files
		}
		key := relative[len(side)+1:]
		file, ok := source[key]
		if !ok {
			return fmt.Errorf("workspace manifest changed")
		}
		if info.Size() != int64(len(file.Content)) {
			return fmt.Errorf("workspace content size changed")
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		file.Content = data
		if digest(map[string]File{key: file}) != expected {
			return fmt.Errorf("workspace content changed")
		}
		seen++
		return nil
	})
	if err != nil {
		return err
	}
	if seen != len(m.expected) {
		return fmt.Errorf("workspace source missing")
	}
	return nil
}

// Close removes only this owned artifact. Repeated successful cleanup is safe.
func (m *Materialized) Close() error {
	if m.directory == "" {
		return nil
	}
	if err := os.RemoveAll(m.directory); err != nil {
		return err
	}
	m.directory = ""
	return nil
}
