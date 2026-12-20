package review

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

type pathFlags []string

func (p *pathFlags) String() string { return strings.Join(*p, ", ") }
func (p *pathFlags) Set(value string) error {
	if value == "" {
		return fmt.Errorf("path must not be empty")
	}
	*p = append(*p, value)
	return nil
}

func validFormat(format string) bool {
	return format == "text" || format == "markdown" || format == "json"
}

type options struct {
	selected                   func(string)
	prior                      *sessions.Record
	resume                     bool
	directory                  string
	level, authorLab           string
	site, videoBase, recheck   string
	noLocal, verify, verbose   bool
	base, instructions, format string
	working, publish, dryRun   bool
	allow, deny                pathFlags
}

func (o *options) parse(args []string, stderr io.Writer) error {
	name := "review"
	if o.resume {
		name = "recheck"
	}
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.level, "level", "", "review level: default, medium, deep or auto")
	flags.StringVar(&o.authorLab, "author-lab", "", "author lab for reviewer selection")
	baseHelp := "base revision (default branch)"
	if o.resume {
		baseHelp = "base revision (defaults to the saved base commit)"
	}
	flags.StringVar(&o.base, "base", "", baseHelp)
	flags.BoolVar(&o.working, "working", false, "review uncommitted changes, including untracked files")
	flags.StringVar(&o.instructions, "instructions", "", "review instructions (up to 4000 bytes)")
	flags.StringVar(&o.site, "site", "", "record browser checks on an isolated http://127.0.0.1:PORT site")
	flags.StringVar(&o.videoBase, "video-url", "", "HTTPS directory serving your recorded videos (requires --site)")
	if !o.resume {
		flags.StringVar(&o.recheck, "recheck", "", "reassess a specific saved review")
		flags.BoolVar(&o.noLocal, "no-local", false, "omit personal rules and repository feedback")
	}
	flags.BoolVar(&o.verbose, "verbose", false, "show all inspections, usage and review ID in text output")
	flags.BoolVar(&o.verify, "verify", false, "double-check new findings in a fresh model session")
	flags.StringVar(&o.format, "format", "text", "output format: text, markdown or json")
	if !o.resume {
		flags.BoolVar(&o.publish, "publish", false, "post a review of committed changes on the current GitHub PR")
	}
	flags.BoolVar(&o.dryRun, "dry-run", false, "preview files and destination offline")
	flags.Var(&o.allow, "allow-path", "allow an exact sensitive path (repeatable; may disclose secrets)")
	flags.Var(&o.deny, "exclude-path", "withhold this exact file (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	switch o.level {
	case "", "default", "medium", "deep", "auto":
	default:
		err := fmt.Errorf("diffuse review: --level must be default, medium, deep or auto")
		fmt.Fprintln(stderr, err)
		return err
	}
	if o.authorLab != "" && (!config.ValidLab(o.authorLab) || (o.level != "" && o.level != "auto")) {
		err := fmt.Errorf("diffuse review: --author-lab needs a lowercase lab name and cannot override a pinned level")
		fmt.Fprintln(stderr, err)
		return err
	}
	if o.working && o.publish {
		err := fmt.Errorf("diffuse review: --publish requires committed changes and cannot be used with --working")
		fmt.Fprintln(stderr, err)
		return err
	}
	invalidRecheck := o.recheck != "" && (o.publish || o.noLocal)
	invalidPreview := o.dryRun && (o.publish || o.format == "markdown")
	if flags.NArg() != 0 || !validFormat(o.format) || len(o.instructions) > engine.MaxInstructions || invalidPreview || invalidRecheck {
		err := fmt.Errorf("diffuse review: invalid arguments; use 'diffuse review --help'")
		fmt.Fprintln(stderr, err)
		return err
	}
	return nil
}
