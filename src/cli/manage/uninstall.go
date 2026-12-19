package manage

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/arocomputer/diffuse/src/cli/service"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/home"
)

func uninstall(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dryRun := flags.Bool("dry-run", false, "show what would be removed, and remove nothing")
	all := flags.Bool("all", false, "remove reviews, keys, model cache and config")
	yes := flags.Bool("yes", false, "do not ask for confirmation")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse uninstall: takes no arguments")
		return 2
	}
	if !*all && !*dryRun {
		fmt.Fprintln(stderr, "diffuse uninstall: pass --all to remove reviews, keys, model cache and config, or --dry-run to preview")
		return 2
	}
	base, entries, err := places()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse uninstall:", err)
		return 3
	}
	if userHome, err := os.UserHomeDir(); base == "/" || (err == nil && base == filepath.Clean(userHome)) {
		fmt.Fprintf(stderr, "diffuse uninstall: refusing to remove %s; DIFFUSE_HOME must be a directory used only by Diffuse\n", base)
		return 2
	}
	var targets []place
	for _, p := range entries {
		if inside(base, p.path) {
			if _, ok := size(p.path); ok {
				targets = append(targets, p)
			}
		}
	}
	t := term.New(out)
	t.Header("Uninstall")
	if len(targets) == 0 {
		t.Say("Nothing to remove.")
		t.Blank()
		return 0
	}
	var total int64
	for _, p := range targets {
		n, _ := size(p.path)
		total += n
		t.Say("%s  %s", term.Text(p.path), t.Dim(human(n)+" · "+p.what))
	}
	if *dryRun {
		t.Blank()
		t.Say("Dry run: nothing was removed (%s would be freed).", human(total))
		t.Blank()
		return 0
	}
	if !*yes {
		if !term.Interactive() {
			fmt.Fprintln(stderr, "diffuse uninstall: not at a terminal; pass --yes to remove these")
			return 2
		}
		t.Blank()
		t.Prompt("Remove these? [y/N]")
		var answer string
		fmt.Fscanln(term.Input, &answer)
		if !strings.HasPrefix(strings.ToLower(answer), "y") {
			t.Say("Nothing was removed.")
			return 0
		}
	}
	if control, err := os.Open(base); err == nil {
		defer control.Close()
		if syscall.Flock(int(control.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			fmt.Fprintln(stderr, "diffuse uninstall: another setup or service change is in progress")
			return 1
		}
	} else if !os.IsNotExist(err) {
		fmt.Fprintln(stderr, "diffuse uninstall:", err)
		return 1
	}
	if watch, err := os.Open(home.GitHubDir(base)); err == nil {
		defer watch.Close()
		if syscall.Flock(int(watch.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			fmt.Fprintln(stderr, "diffuse uninstall: run diffuse down before removing machine data")
			return 1
		}
	} else if !os.IsNotExist(err) {
		fmt.Fprintln(stderr, "diffuse uninstall:", err)
		return 1
	}
	if err := service.Remove(base); err != nil {
		fmt.Fprintln(stderr, "diffuse uninstall:", err)
		return 1
	}
	for _, p := range targets {
		remove := os.RemoveAll
		if p.name == "key" || p.name == "accounts" || p.name == "config" {
			remove = os.Remove
		}
		if err := remove(p.path); err != nil {
			fmt.Fprintln(stderr, "diffuse uninstall:", err)
			return 1
		}
	}
	os.Remove(filepath.Join(base, "data"))
	os.Remove(base)
	t.Blank()
	t.OK("Removed", human(total)+" freed")
	t.Say("Remove the binary with your original installer.")
	t.Blank()
	return 0
}

func inside(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
