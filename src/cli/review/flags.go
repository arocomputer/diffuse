package review

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/arocomputer/diffuse/src/engine"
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
	site, videoBase, recheck   string
	noLocal, verify            bool
	base, instructions, format string
	working, publish, dryRun   bool
	allow, deny                pathFlags
}

func (o *options) parse(args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.base, "base", "", "compare against this revision (default: the repository's default branch)")
	flags.BoolVar(&o.working, "working", false, "review uncommitted changes, new files included, instead of committed branch work")
	flags.StringVar(&o.instructions, "instructions", "", "extra guidance for this run, such as a focus area (at most 4000 bytes)")
	flags.StringVar(&o.site, "site", "", "allow optional recorded browser scenarios on an isolated http://127.0.0.1:PORT test site")
	flags.StringVar(&o.videoBase, "video-url", "", "HTTPS directory serving your recorded videos (requires --site)")
	flags.StringVar(&o.recheck, "recheck", "", "reassess findings from a saved local review ID")
	flags.BoolVar(&o.noLocal, "no-local", false, "omit personal rules and repository feedback")
	flags.BoolVar(&o.verify, "verify", false, "double-check new findings in a fresh model session")
	flags.StringVar(&o.format, "format", "text", "output format: text, markdown or json")
	flags.BoolVar(&o.publish, "publish", false, "post the review to the GitHub pull request this CI job runs for (see docs/github.md)")
	flags.BoolVar(&o.dryRun, "dry-run", false, "show what would be sent and to whom, without contacting the provider")
	flags.Var(&o.allow, "allow-path", "send this exact withheld file anyway (repeatable; may disclose secrets)")
	flags.Var(&o.deny, "exclude-path", "withhold this exact file (repeatable)")
	if err := flags.Parse(args); err != nil {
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
