package manage

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/home"
)

type place struct {
	name, path, what string
}

func places() (string, []place, error) {
	base, err := home.Dir()
	if err != nil {
		return "", nil, err
	}
	configPath, err := config.Path()
	if err != nil {
		return "", nil, err
	}
	entries := []place{
		{"config", configPath, "your provider settings"},
		{"key", filepath.Join(base, "auth.json"), "saved provider keys"},
		{"videos", filepath.Join(base, "videos"), "browser reproductions"},
		{"reviews", filepath.Join(base, "reviews"), "saved reviews (they quote your changed source)"},
	}
	watch := filepath.Join(base, "watch")
	if info, err := os.Lstat(watch); err == nil && info.IsDir() {
		entries = append(entries, place{"watch", watch, "machine identity, repository objects and pending reviews"})
	}
	cache := filepath.Join(base, "cache")
	if info, err := os.Lstat(cache); err == nil && info.IsDir() {
		entries = append(entries, place{"catalog", filepath.Join(cache, "models.json"), "models.dev metadata"})
	}
	for _, p := range config.All() {
		if p.Local {
			continue
		}
		path := filepath.Join(base, "auth-"+p.ID+".key")
		if p.ID == config.ChatGPT {
			path = filepath.Join(base, "chatgpt.key")
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			description := "saved " + p.ID + " key"
			if p.ID == config.ChatGPT {
				description = "ChatGPT registration and session"
			}
			entries = append(entries, place{"key", path, description})
		}
	}
	return base, entries, nil
}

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

func paths(args []string, out, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "diffuse paths: takes no arguments")
		return 2
	}
	base, all, err := places()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse paths:", err)
		return 3
	}
	t := term.New(out)
	t.Header("paths")
	t.Say("%-9s %s", "home", t.Code(term.Text(base)))
	if t.Interactive() {
		t.Blank()
		t.Say("%-9s %s", "rules", "rules.md")
	} else {
		t.Say("%-9s %s", "rules", term.Text(filepath.Join(base, "rules.md")))
	}
	for _, p := range all {
		detail := "not created yet"
		if n, ok := size(p.path); ok {
			detail = human(n)
		}
		if t.Interactive() {
			t.Say("%-9s %-19s %s", p.name, term.Text(strings.TrimPrefix(p.path, base+string(os.PathSeparator))), t.Dim(detail))
		} else {
			t.Say("%-9s %s  %s", p.name, term.Text(p.path), detail+" · "+p.what)
		}
	}
	t.Blank()
	return 0
}
