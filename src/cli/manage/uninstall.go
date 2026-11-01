package manage

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
)

// uninstall removes what Diffuse installed under its home directory. By default
// that is the managed agents (the large part); --all also removes saved reviews and
// the config. It never touches your own agents or the diffuse program itself.
func uninstall(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dryRun := flags.Bool("dry-run", false, "show what would be removed, and remove nothing")
	all := flags.Bool("all", false, "also remove saved reviews and the config")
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
	base, all_, err := places()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse uninstall:", err)
		return 3
	}
	if userHome, err := os.UserHomeDir(); base == "/" || (err == nil && base == filepath.Clean(userHome)) {
		fmt.Fprintf(stderr, "diffuse uninstall: refusing to remove %s; DIFFUSE_HOME must be a directory used only by diffuse\n", base)
		return 2
	}
	var targets []place
	for _, p := range all_ {
		if (p.name == "agents" || *all) && inside(base, p.path) {
			if _, ok := size(p.path); ok {
				targets = append(targets, p)
			}
		}
	}
	t := term.New(out)
	t.Blank()
	if len(targets) == 0 {
		t.Say("Nothing to remove.")
		t.Blank()
		return 0
	}
	var total int64
	for _, p := range targets {
		n, _ := size(p.path)
		total += n
		t.Say("%s  %s", p.path, t.Dim(human(n)+" · "+p.what))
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
	for _, p := range targets {
		if err := os.RemoveAll(p.path); err != nil {
			fmt.Fprintln(stderr, "diffuse uninstall:", err)
			return 1
		}
	}
	if *all {
		os.Remove(base) // only succeeds if nothing else lives there
	}
	t.Blank()
	t.OK("Removed", human(total)+" freed")
	t.Say("Your own agents are untouched. To remove the diffuse program itself, delete it")
	t.Say("the way you installed it.")
	t.Blank()
	return 0
}

// inside reports whether path is strictly within base.
func inside(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
