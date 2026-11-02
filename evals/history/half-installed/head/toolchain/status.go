// Package toolchain inspects and repairs the locally installed review toolchains.
package toolchain

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// State is what Status found in a toolchain directory.
type State int

const (
	// Missing means nothing was ever installed there.
	Missing State = iota
	// Ready means the install completed.
	Ready
	// Broken means files are present but the install is incomplete or damaged.
	Broken
)

// Status inspects one toolchain directory. Install writes bin/agent first and the
// VERSION marker last, so files without a marker are an interrupted install.
func Status(dir string) (State, error) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return Missing, nil
	} else if err != nil {
		return Broken, err
	}
	version, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if errors.Is(err, fs.ErrNotExist) {
		return Missing, nil
	}
	if err != nil || strings.TrimSpace(string(version)) == "" {
		return Broken, nil
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "agent")); err != nil {
		return Broken, nil
	}
	return Ready, nil
}

// RepairAll repairs every broken toolchain under root. A toolchain that was never
// installed is left alone: installing one is the operator's choice.
func RepairAll(root string, names []string, repair func(dir string) error) error {
	for _, name := range names {
		dir := filepath.Join(root, name)
		state, err := Status(dir)
		if err != nil {
			return err
		}
		if state != Broken {
			continue
		}
		if err := repair(dir); err != nil {
			return fmt.Errorf("repair %s: %w", name, err)
		}
	}
	return nil
}
