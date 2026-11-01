// Command diffuse reviews code changes with a model or agent you choose. This file is
// dispatch only: the table of commands, the usage text and the version. Each command
// lives in its own package (review, manage, complete) and the terminal in term; none
// of them, and nothing here, captures, judges or publishes a review itself, calls a
// provider directly, or phones home.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/arocomputer/diffuse/src/cli/complete"
	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/review"
)

const usage = `Usage: diffuse <command>

  setup        Choose the reviewer (diffuse with your provider key, Claude Code or Codex) and get it ready
  review       Review your changes; 'diffuse review --help' lists the options
               review show [ID]   reopen a saved review
  doctor       Check the reviewer works, without calling a model
  update       Update diffuse and its own agents; --check only reports diffuse versions
  uninstall    Remove what diffuse installed (--dry-run shows it first)
  paths        Show where diffuse keeps things, and how big they are
  completions  bash | zsh | fish
  version

review sends your changed source to the model provider or agent you set up.
Run 'diffuse review --dry-run' first to see exactly what, and where.
`

// commands maps each command name to the package that handles it; every handler
// receives the full argument list, its own name first.
var commands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"setup":       manage.Run,
	"doctor":      manage.Run,
	"update":      manage.Run,
	"uninstall":   manage.Run,
	"paths":       manage.Run,
	"review":      review.Run,
	"completions": complete.Run,
}

// run handles the CLI without exiting, so callers can test its status.
func run(args []string, stdout, stderr io.Writer) int {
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

// main translates the command result into a process exit status.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
