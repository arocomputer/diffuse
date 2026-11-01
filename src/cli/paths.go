package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/home"
	"github.com/arocomputer/diffuse/src/ui"
)

// place is one thing Diffuse keeps under its home directory.
type place struct {
	name, path, what string
}

// places lists what Diffuse stores and where. Everything is inside the Diffuse home
// directory, so finding it, and removing it, is one directory.
func places() (string, []place, error) {
	base, err := home.Dir()
	if err != nil {
		return "", nil, err
	}
	configPath, err := config.Path()
	if err != nil {
		return "", nil, err
	}
	return base, []place{
		{"config", configPath, "your reviewer choice"},
		{"agents", filepath.Join(base, "agents"), "Diffuse's own Claude Code and Codex, and their sign-ins"},
		{"reviews", filepath.Join(base, "reviews"), "saved reviews (they quote your changed source)"},
	}, nil
}

// size sums the bytes under path, or reports that it does not exist.
func size(path string) (int64, bool) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, false
	}
	if !info.IsDir() {
		return info.Size(), true
	}
	var total int64
	filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, true
}

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// pathsCommand shows where Diffuse keeps everything and how big it is.
func pathsCommand(args []string, out, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "diffuse paths: takes no arguments")
		return 2
	}
	base, all, err := places()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse paths:", err)
		return 3
	}
	term := ui.New(out)
	term.Heading("Where Diffuse keeps things")
	term.Say("%-9s %s", "home", base)
	for _, p := range all {
		detail := "not created yet"
		if n, ok := size(p.path); ok {
			detail = human(n)
		}
		term.Say("%-9s %s  %s", p.name, p.path, term.Dim(detail+" · "+p.what))
	}
	term.Blank()
	return 0
}
