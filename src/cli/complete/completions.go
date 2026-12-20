// Package complete generates shell completions from a shared command catalog.
package complete

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/store/config"
)

type command struct {
	name, summary string
	flags, subs   []string
	values        map[string][]string
}

var reviewFlagNames = []string{"--base", "--working", "--level", "--author-lab", "--site", "--video-url", "--no-local", "--recheck", "--verify", "--verbose", "--instructions", "--format", "--publish", "--dry-run", "--allow-path", "--exclude-path"}

var catalog = []command{
	{"disconnect", "stop watching a repository", nil, []string{"github"}, nil},
	{"connect", "register a repository", nil, []string{"github"}, nil},
	{"up", "watch pull requests", []string{"--foreground", "--once"}, nil, nil},
	{"status", "show automatic reviews", []string{"--watch"}, nil, nil},
	{"history", "browse reviews", []string{"--github", "--format"}, nil, nil},
	{"recheck", "revisit findings", slices.DeleteFunc(slices.Clone(reviewFlagNames), func(s string) bool { return s == "--publish" || s == "--no-local" || s == "--recheck" }), nil, nil},
	{"feedback", "rate a finding", nil, nil, nil},
	{"logs", "show review activity", nil, nil, nil},
	{"down", "stop automatic reviews", nil, nil, nil},
	{"settings", "manage reviewer settings", []string{"--refresh"}, nil, nil},
	{"setup", "configure reviews and GitHub", []string{"--provider", "--model", "--endpoint"}, nil, map[string][]string{
		"--provider": providerChoices(),
	}},
	{"review", "review your changes", reviewFlagNames, []string{"show", "feedback"}, map[string][]string{
		"--level": {"default", "medium", "deep", "auto"},
	}},
	{"login", "sign in and select a provider", []string{"--offline", "--list", "--migrate"}, append(config.LoginProviders(), "opencode-zen"), nil},
	{"logout", "sign out of a provider", nil, append(config.LoginProviders(), "opencode-zen"), nil},
	{"doctor", "check the reviewer works", []string{"--format", "--online"}, config.LoginProviders()[2:], nil},
	{"update", "update Diffuse", []string{"--check"}, nil, nil},
	{"uninstall", "remove reviews, keys, cache and config with --all", []string{"--dry-run", "--all", "--yes"}, nil, nil},
	{"paths", "show where Diffuse keeps things", nil, nil, nil},
	{"completions", "print a shell completion script", nil, []string{"bash", "zsh", "fish"}, nil},
	{"version", "print the version", nil, nil, nil},
}

func providerChoices() []string {
	var ids []string
	for _, p := range config.All() {
		ids = append(ids, p.ID)
	}
	return append(ids, config.Custom)
}

// Run writes the completion script for the shell named after the command.
func Run(args []string, out, stderr io.Writer) int {
	args = args[1:]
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
	fmt.Fprintf(&b, "  if [ \"$COMP_CWORD\" -eq 1 ]; then COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")); return; fi\n", names())
	b.WriteString("  case \"${COMP_WORDS[1]} ${COMP_WORDS[COMP_CWORD-1]}\" in\n")
	for _, c := range catalog {
		for _, flag := range slices.Sorted(maps.Keys(c.values)) {
			fmt.Fprintf(&b, "    \"%s %s\") COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")); return ;;\n", c.name, flag, strings.Join(c.values[flag], " "))
		}
	}
	b.WriteString("  esac\n  case \"${COMP_WORDS[1]}\" in\n")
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
	b.WriteString("  )\n  if (( CURRENT == 2 )); then _describe 'command' commands; return; fi\n  case \"$words[2] $words[CURRENT-1]\" in\n")
	for _, c := range catalog {
		for _, flag := range slices.Sorted(maps.Keys(c.values)) {
			fmt.Fprintf(&b, "    '%s %s') compadd -- %s; return ;;\n", c.name, flag, strings.Join(c.values[flag], " "))
		}
	}
	b.WriteString("  esac\n  case $words[2] in\n")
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
			line := fmt.Sprintf("complete -c diffuse -n '__fish_seen_subcommand_from %s' -l %s", c.name, strings.TrimPrefix(flag, "--"))
			if values := c.values[flag]; len(values) > 0 {
				line += fmt.Sprintf(" -x -a '%s'", strings.Join(values, " "))
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}
