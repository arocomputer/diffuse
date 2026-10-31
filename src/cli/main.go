// Command diffuse provides local capture and operator-configured model reviews.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `Usage: diffuse [version|help|capture|review|database]

  capture [--base REV] [--committed | --include-untracked]
    Print a captured local change manifest as JSON. Default: working tree vs HEAD.
    --committed selects branch history and locally discovered or explicit base.

  review --endpoint URL --model ID [--base REV] [--working] [--format text|json]
    Review committed branch changes with an explicitly selected Chat Completions API.
    Run 'diffuse review --help' for disclosure, credentials and execution limits.

  review show|status|cancel ID [--database-env NAME] [--format text|json]
    Inspect or cancel a durable job without invoking a model.
  database migrate [--database-env NAME]
    Explicitly apply checksummed review-store migrations.

capture never calls a provider. review can disclose admitted source to your endpoint.
No server or external-agent process adapter is implemented.
`

// run handles the CLI without exiting, so callers can test its status.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "capture" {
		return capture(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "review" {
		if len(args) > 1 && (args[1] == "show" || args[1] == "status" || args[1] == "cancel") {
			return recordCommand(args[1:], stdout, stderr)
		}
		return review(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "database" {
		return databaseCommand(args[1:], stdout, stderr)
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
			fmt.Fprintln(stdout, "diffuse v2-dev")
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
