// Package cli is the diffuse command: dispatch only, the table of commands, the usage
// text and the version. Each command lives in its own package (review, manage,
// complete) and the terminal in term; none of them, and nothing here, captures, judges
// or publishes a review itself, calls a provider directly, or phones home. main.go at
// the repository root calls Main, so the installed program is named diffuse.
package cli

import (
	"fmt"
	"io"

	"github.com/arocomputer/diffuse/src/cli/complete"
	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/review"
)

const usage = `Usage: diffuse <command>

  settings     Manage providers, default model, shortlist and timeout
  setup        Configure the model provider and model
  auth         Manage saved provider keys (login, list, check, logout, migrate)
  review       Review your changes; 'diffuse review --help' lists the options
               review show [ID]   reopen a saved review
  doctor       Check the reviewer works, without calling a model
  update       Update diffuse. --check only reports diffuse versions
  uninstall    Remove reviews, keys, cache and config with --all (--dry-run shows it first)
  paths        Show where diffuse keeps things, and how big they are
  completions  bash | zsh | fish
  version

review sends your changed source to the model provider you set up.
Run 'diffuse review --dry-run' first to see exactly what, and where.
`

// commands maps each command name to the package that handles it; every handler
// receives the full argument list, its own name first.
var commands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"settings":    manage.Run,
	"setup":       manage.Run,
	"auth":        manage.Run,
	"doctor":      manage.Run,
	"update":      manage.Run,
	"uninstall":   manage.Run,
	"paths":       manage.Run,
	"review":      review.Run,
	"completions": complete.Run,
}

// Main runs the command line without exiting and returns the process status.
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if command, ok := commands[args[0]]; ok {
		return command(args, stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		if len(args) == 1 {
			fmt.Fprint(stdout, usage)
			return 0
		}
	case "version", "--version":
		if len(args) == 1 {
			fmt.Fprintln(stdout, "diffuse", manage.Version())
			return 0
		}
	}
	fmt.Fprintln(stderr, "diffuse: unsupported command; use 'diffuse help'")
	return 2
}
