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
	if err := home.CheckData(base); err != nil {
		return "", nil, err
	}
	entries := []place{
		{"config", configPath, "personal settings"},
		{"accounts", filepath.Join(base, "auth.json"), "provider keys and sign-ins"},
		{"sessions", filepath.Join(base, "sessions"), "saved reviews and feedback"},
		{"github", filepath.Join(base, "data", "github"), "machine identity, Git objects and pending reviews"},
		{"recordings", filepath.Join(base, "data", "recordings"), "browser checks"},
		{"cache", filepath.Join(base, "data", "cache"), "rebuildable model catalog"},
	}
	for _, old := range []string{"config.toml", "reviews", "watch", "videos", "cache"} {
		path := filepath.Join(base, old)
		if _, err := os.Lstat(path); err == nil {
			entries = append(entries, place{"legacy", path, "previous installation"})
		}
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

func compactPath(path string) string {
	if user, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, user+"/") {
		return "~" + strings.TrimPrefix(path, user)
	}
	return path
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
	t.Header("Paths")
	width := t.Width()
	row := func(name, path, detail string) {
		if detail != "" {
			gap := max(2, 21-term.Cells(path))
			if width > 0 && 14+term.Cells(path)+gap+term.Cells(detail) >= width {
				gap = 2
			}
			detail = strings.Repeat(" ", gap) + t.Dim(detail)
		}
		if width > 0 && 14+term.Cells(path)+term.Cells(detail) >= width {
			t.Say("%s%s", name, detail)
			for _, part := range term.Hardwrap(path, max(1, width-5)) {
				t.Say("  %s", part)
			}
			return
		}
		t.Say("%-11s %s%s", name, path, detail)
	}
	if t.Interactive() {
		row("Home", t.Code(term.Text(compactPath(base))), "")
		t.Blank()
		row("Guidance", "AGENTS.md", "")
	} else {
		t.Say("%-11s %s", "home", term.Text(base))
		t.Say("%-11s %s", "guidance", term.Text(filepath.Join(base, "AGENTS.md")))
	}
	for _, p := range all {
		detail := "not created yet"
		if n, ok := size(p.path); ok {
			detail = human(n)
		} else if t.Interactive() {
			detail = "—"
		}
		if t.Interactive() {
			name := strings.ToUpper(p.name[:1]) + p.name[1:]
			path := term.Text(strings.TrimPrefix(p.path, base+string(os.PathSeparator)))
			row(name, path, detail)
		} else {
			t.Say("%-11s %s  %s", p.name, term.Text(p.path), detail+" · "+p.what)
		}
	}
	t.Blank()
	return 0
}
