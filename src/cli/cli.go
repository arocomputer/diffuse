// Package cli dispatches Diffuse commands and maps their results to exit codes.
package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/arocomputer/diffuse/src/cli/complete"
	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/review"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/cli/watch"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/home"
)

func help(out io.Writer) {
	t := term.New(out)
	t.Heading("Diffuse")
	width := t.Width()
	wrap := func(text string, indent int) string {
		if width <= indent+1 {
			return text
		}
		return strings.ReplaceAll(ansi.Wrap(text, width-indent-1, ""), "\n", "\n"+strings.Repeat(" ", indent))
	}
	row := func(command, detail string) {
		if width > 0 && width < 35 {
			t.Say("%s", t.Code(command))
			t.Say("  %s", wrap(detail, 4))
		} else {
			t.Say("%s  %s", t.Code(fmt.Sprintf("%-17s", command)), wrap(detail, 21))
		}
	}
	row("review", "Review changes")
	row("review show", "Open a report")
	row("recheck", "Recheck issues")
	row("history", "Browse reviews")
	row("feedback", "Rate a finding")
	t.Blank()
	row("connect github", "Register repo")
	row("disconnect github", "Unlink repo")
	row("up", "Start watching")
	row("status", "Review activity")
	row("logs", "Recent logs")
	row("down", "Stop watching")
	t.Blank()
	row("login", "Sign in")
	row("logout", "Sign out")
	row("settings", "Models and accounts")
	row("setup", "Initial setup")
	t.Blank()
	row("doctor", "Run diagnostics")
	row("paths", "Files and sizes")
	row("update", "Update Diffuse")
	row("uninstall", "Remove data")
	row("completions", "Shell completion")
	row("version", "Show version")
	t.Blank()
	t.Say("%s", wrap("Reviews send code to your provider.", 2))
	if width > 0 && width < 58 {
		t.Say("%s", t.Code("diffuse review --dry-run"))
		t.Say("%s", t.Dim(wrap("Preview files and destination", 2)))
	} else {
		t.Say("%s  %s", t.Code("diffuse review --dry-run"), t.Dim("Preview files and destination"))
	}
	t.Blank()
}

var commands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"disconnect":  watch.Run,
	"connect":     watch.Run,
	"up":          watch.Run,
	"status":      watch.Run,
	"logs":        watch.Run,
	"down":        watch.Run,
	"settings":    manage.Run,
	"setup":       setup,
	"login":       manage.Run,
	"logout":      manage.Run,
	"doctor":      manage.Run,
	"update":      manage.Run,
	"uninstall":   manage.Run,
	"paths":       manage.Run,
	"review":      review.Run,
	"feedback":    review.Run,
	"history":     review.Run,
	"recheck":     review.Run,
	"completions": complete.Run,
}

// Main runs the command line without exiting and returns the process status.
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		help(stdout)
		return 0
	}
	if command, ok := commands[args[0]]; ok {
		if needsUpgrade(args) {
			upgrades := []func() error{home.Migrate, config.MigrateAccounts}
			if args[0] != "setup" {
				upgrades = append(upgrades, config.MigrateSettings)
			}
			for _, upgrade := range upgrades {
				if err := upgrade(); err != nil {
					fmt.Fprintln(stderr, "diffuse: upgrade:", err)
					return 2
				}
			}
		}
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

// needsUpgrade leaves diagnostics, previews and service shutdown available
// even if an old installation needs manual attention.
func needsUpgrade(args []string) bool {
	switch args[0] {
	case "doctor", "paths", "uninstall", "completions", "update", "down", "logs", "status":
		return false
	}
	for _, arg := range args[1:] {
		flag, value, _ := strings.Cut(arg, "=")
		switch strings.TrimLeft(flag, "-") {
		case "h", "help", "list":
			if strings.HasPrefix(arg, "-") {
				return false
			}
		case "dry-run":
			if strings.HasPrefix(arg, "-") && value != "false" && value != "0" {
				return false
			}
		}
	}
	return true
}
