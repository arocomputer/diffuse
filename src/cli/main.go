// Command diffuse provides local capture and operator-configured model reviews.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const usage = `Usage: diffuse [version|help|init|login|doctor|settings|review|eval|debug]

  init [--name NAME] [--kind api|claude|codex|command] [--endpoint URL] [--model ID]
    Write an execution profile to ~/.diffuse/config.toml (DIFFUSE_HOME overrides).
  login [PROFILE] [-- vendor args]
    Sign a claude or codex profile in with the vendor's own flow, into a private directory.
  doctor [PROFILE] [--format text|json]
    Check a profile (sandbox, sign-in, key) without calling a model.
  settings list | get KEY | set KEY VALUE | unset KEY | path
    Inspect and edit the configuration.

  review [--profile NAME] [--base REV] [--working] [--format text|json]
    Review committed branch changes using your default profile.
    Run 'diffuse review --help' for disclosure, credentials and execution limits.

  review show [ID] | status [ID | --commit SHA] | list | prune [--keep N]
    Reopen, check, list and prune saved reviews for this repository; no model call.

  eval [DIR] [--profile NAME] [--repeat N] [--verify] [--format text|json]
    Score a profile against labelled cases (default ~/.diffuse/evals). Sends case source to the provider.

  debug capture [--base REV] [--committed | --include-untracked]
    Print a captured local change manifest as JSON; calls no provider.

review can disclose admitted source to your endpoint.
No server is implemented; external agents run sandboxed (see docs/agents.md).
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
	if len(args) > 0 && args[0] == "init" {
		return initCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "eval" {
		return evalCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "doctor" {
		return doctorCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "login" {
		return loginCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "settings" {
		return settingsCommand(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "debug" {
		if len(args) > 1 && args[1] == "capture" {
			return capture(args[2:], stdout, stderr)
		}
		fmt.Fprintln(stderr, "diffuse debug: use 'diffuse debug capture --help'")
		return 2
	}
	if len(args) > 0 && args[0] == "review" {
		if len(args) > 1 && (args[1] == "show" || args[1] == "status" || args[1] == "list" || args[1] == "prune") {
			return recordCommand(args[1:], stdout, stderr)
		}
		return review(args[1:], stdout, stderr)
	}
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if len(args) == 1 {
		switch args[0] {
		case "help", "-h", "--help":
			fmt.Fprint(stdout, usage)
			return 0
		case "version", "--version":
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
