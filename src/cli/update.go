package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/ui"
)

// updateCommand brings the managed agents to the versions this Diffuse is pinned to.
// Diffuse itself will update here too once releases are published; until then it is
// updated by installing a newer build.
func updateCommand(args []string, out, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "diffuse update: takes no arguments")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	term := ui.New(out)
	term.Blank()
	failed := false
	for _, name := range managed.Names() {
		label := managed.Label(name)
		switch installed := managed.Installed(name); {
		case installed == "":
			term.Say("%s  %s", label, term.Dim("not installed (run 'diffuse setup' to choose it)"))
		case managed.Current(name):
			term.OK(label+" "+installed, "up to date")
		default:
			bar := term.Progress("Updating "+label+" to "+managed.Version(name), label+" "+managed.Version(name))
			var total int64
			if err := managed.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) }); err != nil {
				bar.Fail(err.Error())
				failed = true
				continue
			}
			bar.Done(ui.Size(total) + ", checksum verified, still signed in")
		}
	}
	term.Say("Diffuse  %s", term.Dim("no release channel yet; update by installing a newer build"))
	term.Blank()
	if failed {
		return 1
	}
	return 0
}
