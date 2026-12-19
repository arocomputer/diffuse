// Package cli dispatches Diffuse commands and maps their results to exit codes.
package cli

import (
	"fmt"
	"io"

	"github.com/arocomputer/diffuse/src/cli/complete"
	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/review"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/cli/watch"
)

func help(out io.Writer) {
	t := term.New(out)
	t.Heading("diffuse")
	row := func(command, detail string) {
		t.Say("  %s  %s", t.Code(fmt.Sprintf("%-17s", command)), detail)
	}
	row("review", "Review changes")
	row("review show", "Open a saved review")
	row("review feedback", "Rate a finding")
	t.Blank()
	row("connect github", "Register a repository on this machine")
	row("disconnect github", "Stop watching a repository")
	row("start", "Watch pull requests")
	row("status", "List watched repositories")
	row("logs", "Show recent review activity")
	row("stop", "Stop automatic reviews")
	t.Blank()
	row("login", "Connect a provider")
	row("logout", "Disconnect a provider")
	row("settings", "Models, accounts and timeout")
	row("setup", "Configure reviews and GitHub")
	t.Blank()
	row("doctor", "Check configuration")
	row("paths", "Local files and sizes")
	row("update", "Check for updates and install")
	row("uninstall", "Remove local data")
	row("completions", "Shell completions")
	row("version", "Installed version")
	t.Blank()
	t.Say("Reviews send code to your provider.")
	t.Say("%s  %s", t.Code("diffuse review --dry-run"), t.Dim("Preview files and destination"))
	t.Blank()
}

var commands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"disconnect":  watch.Run,
	"connect":     watch.Run,
	"start":       watch.Run,
	"status":      watch.Run,
	"logs":        watch.Run,
	"stop":        watch.Run,
	"settings":    manage.Run,
	"setup":       setup,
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
		help(stdout)
		return 0
	}
	if command, ok := commands[args[0]]; ok {
		return command(args, stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		if len(args) == 1 {
			help(stdout)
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
