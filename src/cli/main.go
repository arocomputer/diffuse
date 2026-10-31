// Command diffuse is the v2 application entrypoint. Review execution is not wired yet.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `Usage: diffuse [version|help|capture]

  capture [--base REV] [--include-untracked]
    Print a captured local change manifest as JSON. Default base: HEAD.

No agent runs and no review is produced. Server and review commands are not implemented.
`

// run handles the CLI without exiting, so callers can test its status.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "capture" {
		return capture(args[1:], stdout, stderr)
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
