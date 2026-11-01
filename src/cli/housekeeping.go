package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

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

// uninstallCommand removes what Diffuse installed under its home directory. By default
// that is the managed agents (the large part); --all also removes saved reviews and
// the config. It never touches your own agents or the diffuse program itself.
func uninstallCommand(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dryRun := flags.Bool("dry-run", false, "show what would be removed, and remove nothing")
	all := flags.Bool("all", false, "also remove saved reviews and the config")
	yes := flags.Bool("yes", false, "do not ask for confirmation")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse uninstall: takes no arguments")
		return 2
	}
	base, all_, err := places()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse uninstall:", err)
		return 3
	}
	if userHome, err := os.UserHomeDir(); base == "/" || (err == nil && base == filepath.Clean(userHome)) {
		fmt.Fprintf(stderr, "diffuse uninstall: refusing to remove %s; DIFFUSE_HOME must be a directory used only by Diffuse\n", base)
		return 2
	}
	var targets []place
	for _, p := range all_ {
		if (p.name == "agents" || *all) && inside(base, p.path) {
			if _, ok := size(p.path); ok {
				targets = append(targets, p)
			}
		}
	}
	term := ui.New(out)
	term.Blank()
	if len(targets) == 0 {
		term.Say("Nothing to remove.")
		term.Blank()
		return 0
	}
	var total int64
	for _, p := range targets {
		n, _ := size(p.path)
		total += n
		term.Say("%s  %s", p.path, term.Dim(human(n)+" · "+p.what))
	}
	if *dryRun {
		term.Blank()
		term.Say("Dry run: nothing was removed (%s would be freed).", human(total))
		term.Blank()
		return 0
	}
	if !*yes {
		if !interactive() {
			fmt.Fprintln(stderr, "diffuse uninstall: not at a terminal; pass --yes to remove these")
			return 2
		}
		term.Blank()
		term.Prompt("Remove these? [y/N]")
		var answer string
		fmt.Fscanln(input, &answer)
		if !strings.HasPrefix(strings.ToLower(answer), "y") {
			term.Say("Nothing was removed.")
			return 0
		}
	}
	for _, p := range targets {
		if err := os.RemoveAll(p.path); err != nil {
			fmt.Fprintln(stderr, "diffuse uninstall:", err)
			return 1
		}
	}
	if *all {
		os.Remove(base) // only succeeds if nothing else lives there
	}
	term.Blank()
	term.OK("Removed", human(total)+" freed")
	term.Say("Your own agents are untouched. To remove the diffuse program itself, delete it")
	term.Say("the way you installed it.")
	term.Blank()
	return 0
}

// inside reports whether path is strictly within base.
func inside(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// command describes one command for shell completion.
type command struct {
	name, summary string
	flags, subs   []string
}

// reviewFlagNames are review's flags; a test checks they match the real flag set.
var reviewFlagNames = []string{"--base", "--working", "--include-untracked", "--instructions", "--profile", "--format", "--publish", "--dry-run", "--allow-path", "--exclude-path"}

var catalog = []command{
	{"setup", "choose how Diffuse reviews and get it ready", []string{"--reviewer", "--model", "--endpoint"}, nil},
	{"review", "review your changes", reviewFlagNames, []string{"show", "status", "list", "prune"}},
	{"doctor", "check the reviewer works", []string{"--format"}, nil},
	{"update", "update Diffuse's own agents", nil, nil},
	{"uninstall", "remove what Diffuse installed", []string{"--dry-run", "--all", "--yes"}, nil},
	{"paths", "show where Diffuse keeps things", nil, nil},
	{"completions", "print a shell completion script", nil, []string{"bash", "zsh", "fish"}},
	{"init", "write a named profile (scripting)", []string{"--name", "--kind", "--endpoint", "--model", "--api-key-env", "--command", "--sandbox"}, nil},
	{"settings", "list, get, set or unset configuration", nil, []string{"list", "get", "set", "unset", "path"}},
	{"version", "print the version", nil, nil},
}

// completionsCommand prints a completion script for bash, zsh or fish.
func completionsCommand(args []string, out, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: diffuse completions bash|zsh|fish")
		return 2
	}
	var script string
	switch args[0] {
	case "bash":
		script = bashCompletion()
	case "zsh":
		script = zshCompletion()
	case "fish":
		script = fishCompletion()
	default:
		fmt.Fprintf(stderr, "diffuse completions: unsupported shell %q (bash, zsh or fish)\n", args[0])
		return 2
	}
	io.WriteString(out, script)
	return 0
}

func names() string {
	var all []string
	for _, c := range catalog {
		all = append(all, c.name)
	}
	return strings.Join(all, " ")
}

func bashCompletion() string {
	var b strings.Builder
	b.WriteString("# bash completion for diffuse: source <(diffuse completions bash)\n_diffuse() {\n  local cur=\"${COMP_WORDS[COMP_CWORD]}\"\n")
	fmt.Fprintf(&b, "  if [ \"$COMP_CWORD\" -eq 1 ]; then COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")); return; fi\n  case \"${COMP_WORDS[1]}\" in\n", names())
	for _, c := range catalog {
		if len(c.flags)+len(c.subs) > 0 {
			fmt.Fprintf(&b, "    %s) COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")) ;;\n", c.name, strings.Join(append(append([]string{}, c.subs...), c.flags...), " "))
		}
	}
	b.WriteString("  esac\n}\ncomplete -F _diffuse diffuse\n")
	return b.String()
}

func zshCompletion() string {
	var b strings.Builder
	b.WriteString("#compdef diffuse\n# zsh completion for diffuse: diffuse completions zsh > \"${fpath[1]}/_diffuse\"\n_diffuse() {\n  local -a commands\n  commands=(\n")
	for _, c := range catalog {
		fmt.Fprintf(&b, "    '%s:%s'\n", c.name, strings.ReplaceAll(c.summary, "'", ""))
	}
	b.WriteString("  )\n  if (( CURRENT == 2 )); then _describe 'command' commands; return; fi\n  case $words[2] in\n")
	for _, c := range catalog {
		if len(c.flags)+len(c.subs) > 0 {
			fmt.Fprintf(&b, "    %s) compadd -- %s ;;\n", c.name, strings.Join(append(append([]string{}, c.subs...), c.flags...), " "))
		}
	}
	b.WriteString("  esac\n}\n_diffuse \"$@\"\n")
	return b.String()
}

func fishCompletion() string {
	var b strings.Builder
	b.WriteString("# fish completion for diffuse: diffuse completions fish > ~/.config/fish/completions/diffuse.fish\n")
	for _, c := range catalog {
		fmt.Fprintf(&b, "complete -c diffuse -n '__fish_use_subcommand' -a %s -d '%s'\n", c.name, strings.ReplaceAll(c.summary, "'", ""))
		for _, sub := range c.subs {
			fmt.Fprintf(&b, "complete -c diffuse -n '__fish_seen_subcommand_from %s' -a %s\n", c.name, sub)
		}
		for _, flag := range c.flags {
			fmt.Fprintf(&b, "complete -c diffuse -n '__fish_seen_subcommand_from %s' -l %s\n", c.name, strings.TrimPrefix(flag, "--"))
		}
	}
	return b.String()
}
