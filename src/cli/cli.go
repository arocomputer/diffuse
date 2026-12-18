// Package cli dispatches Diffuse commands and maps their results to exit codes.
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
  login        Sign in and select a provider, e.g. diffuse login chatgpt
  logout       Sign out of a provider on this machine
  review       Review your changes; 'diffuse review --help' lists the options
               review show [ID]   reopen a saved review
               review feedback    record a local decision about a finding
  doctor       Check locally or use --online to verify a provider key
  update       Update diffuse. --check only reports diffuse versions
  uninstall    Remove reviews, keys, cache and config with --all (--dry-run shows it first)
  paths        Show where diffuse keeps things, and how big they are
  completions  bash | zsh | fish
  version

review sends your changed source to the model provider you set up.
Run 'diffuse review --dry-run' first to see exactly what, and where.
`

var commands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"settings":    manage.Run,
	"setup":       manage.Run,
	"login":       manage.Run,
	"logout":      manage.Run,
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
