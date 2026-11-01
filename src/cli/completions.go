package main

import (
	"fmt"
	"io"
	"strings"
)

// command describes one command for shell completion.
type command struct {
	name, summary string
	flags, subs   []string
}

// reviewFlagNames are review's flags; a test checks they match the real flag set.
var reviewFlagNames = []string{"--base", "--working", "--include-untracked", "--instructions", "--format", "--publish", "--dry-run", "--allow-path", "--exclude-path"}

var catalog = []command{
	{"setup", "choose how Diffuse reviews and get it ready", []string{"--reviewer", "--model", "--endpoint"}, nil},
	{"review", "review your changes", reviewFlagNames, []string{"show"}},
	{"doctor", "check the reviewer works", []string{"--format"}, nil},
	{"update", "update Diffuse's own agents", nil, nil},
	{"uninstall", "remove what Diffuse installed", []string{"--dry-run", "--all", "--yes"}, nil},
	{"paths", "show where Diffuse keeps things", nil, nil},
	{"completions", "print a shell completion script", nil, []string{"bash", "zsh", "fish"}},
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
