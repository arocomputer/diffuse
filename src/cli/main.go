// Command diffuse reviews code changes with a model or agent you choose. It owns the
// commands and flags (one file per command), the terminal output (term.go, render.go,
// select.go) and the wiring between the other packages; it must not capture, judge or
// publish a review itself, call a provider directly, or phone home.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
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

// version is stamped at release time with -ldflags "-X main.version=v0.1.0".
var version string

// versionString reports the stamped release, else the module version a
// `go install pkg@version` build records, else "dev" for a local build.
func versionString() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// run handles the CLI without exiting, so callers can test its status.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	rest := args[1:]
	switch args[0] {
	case "setup":
		return setupCommand(rest, stdout, stderr)
	case "update":
		return updateCommand(rest, stdout, stderr)
	case "doctor":
		return doctorCommand(rest, stdout, stderr)
	case "uninstall":
		return uninstallCommand(rest, stdout, stderr)
	case "paths":
		return pathsCommand(rest, stdout, stderr)
	case "completions":
		return completionsCommand(rest, stdout, stderr)
	case "review":
		if len(rest) > 0 && rest[0] == "show" {
			return showCommand(rest[1:], stdout, stderr)
		}
		return review(rest, stdout, stderr)
	case "help", "-h", "--help":
		if len(rest) == 0 {
			fmt.Fprint(stdout, usage)
			return 0
		}
	case "version", "--version":
		if len(rest) == 0 {
			fmt.Fprintln(stdout, "diffuse", versionString())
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
