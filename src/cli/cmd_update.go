package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/arocomputer/diffuse/src/agents"
)

// executablePath finds the running binary; tests point it at a disposable file.
var executablePath = os.Executable

// updateCommand explicitly checks GitHub for Diffuse releases and updates installed
// agents to this build's pins. --check only reports Diffuse versions and writes nothing.
func updateCommand(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	check := flags.Bool("check", false, "report current and latest diffuse versions without changing anything")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse update [--check]\n\nCheck GitHub for diffuse releases and update installed agents to this build's pins.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse update: takes only --check; use --help for usage")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	executable, err := executablePath()
	if err != nil && !*check {
		fmt.Fprintln(stderr, "diffuse update:", err)
		return 1
	}
	failed := false
	if err := updateDiffuse(ctx, versionString(), executable, invokedPath(os.Args[0]), *check, out); err != nil {
		fmt.Fprintln(stderr, "diffuse update:", err)
		failed = true
	}
	if *check {
		if failed {
			return 1
		}
		return 0
	}
	term := New(out)
	term.Blank()
	for _, name := range agents.Names() {
		label := agents.Label(name)
		switch installed := agents.Installed(name); {
		case installed == "":
			term.Say("%s  %s", label, term.Dim("not installed (run 'diffuse setup' to choose it)"))
		case agents.Current(name):
			term.OK(label+" "+installed, "up to date")
		default:
			bar := term.Progress("Updating "+label+" to "+agents.Version(name), label+" "+agents.Version(name))
			var total int64
			if err := agents.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) }); err != nil {
				bar.Fail(err.Error())
				failed = true
				continue
			}
			bar.Done(megabytes(total) + ", checksum verified, still signed in")
		}
	}
	term.Blank()
	if failed {
		return 1
	}
	return 0
}
