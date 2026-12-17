package manage

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/agents/diffuse"
	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/cli/term"
)

// doctor checks that the reviewer can run, without calling a model or sending any
// source anywhere. It exits 1 when any check fails, so a script can gate on it.
func doctor(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse doctor [flags]\nChecks the reviewer without calling a model.")
		flags.PrintDefaults()
	}
	format := flags.String("format", "text", "output format: text or json")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*format != "text" && *format != "json") {
		fmt.Fprintln(stderr, "diffuse doctor: invalid arguments; use 'diffuse doctor --help'")
		return 2
	}
	profile, err := agents.Resolve()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse doctor:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	checks := []share.Check{{Name: "reviewer", OK: true, Detail: ReviewerName(profile)}}
	switch profile.Kind {
	case "claude", "codex":
		if agents.Known(profile.Kind) && profile.Executable == "" {
			label := agents.Label(profile.Kind)
			switch installed := agents.Installed(profile.Kind); {
			case installed == "":
				checks = append(checks, share.Check{Name: "installed", OK: false, Detail: label + " is not installed; run 'diffuse setup'"})
			case !agents.Complete(profile.Kind):
				checks = append(checks, share.Check{Name: "installed", OK: false, Detail: label + " " + installed + " is missing a file it needs; run 'diffuse update'"})
			case agents.Current(profile.Kind):
				checks = append(checks, share.Check{Name: "installed", OK: true, Detail: label + " " + installed + " (diffuse's own copy, up to date)"})
			default:
				checks = append(checks, share.Check{Name: "installed", OK: true, Detail: fmt.Sprintf("%s %s; this diffuse is pinned to %s, run 'diffuse update'", label, installed, agents.Version(profile.Kind))})
			}
			if !agents.Complete(profile.Kind) {
				break
			}
		}
		settings, err := agents.ConfigFor(profile, 0)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse doctor:", err)
			return 3
		}
		checks = append(checks, share.Doctor(ctx, settings)...)
	default:
		_, err := diffuse.New(diffuse.Config{Protocol: profile.Protocol, Endpoint: profile.Endpoint, Model: profile.Model})
		checks = append(checks, share.Check{Name: "endpoint and model", OK: err == nil, Detail: cmp.Or(errorText(err), term.Text(profile.Endpoint)+", model "+term.Text(profile.Model))})
		key := os.Getenv(profile.APIKeyEnv) != ""
		required := agents.NeedsKey(profile)
		detail := profile.APIKeyEnv + " is set"
		if !key {
			detail = profile.APIKeyEnv + " is not set"
			if !required {
				detail += " (fine for a local server)"
			}
		}
		checks = append(checks, share.Check{Name: "api key", OK: key || !required, Detail: detail})
		// Either mode reviews; the check says which one this host gets.
		if profile.Protocol == diffuse.Responses {
			checks = append(checks, share.Check{Name: "review tools", OK: true, Detail: "read and search"})
		} else if _, err := agents.Shell(); err != nil {
			checks = append(checks, share.Check{Name: "sandboxed bash", OK: true, Detail: "not available (" + err.Error() + "); the reviewer uses read and search"})
		} else {
			checks = append(checks, share.Check{Name: "sandboxed bash", OK: true, Detail: "bubblewrap"})
		}
	}
	failed := false
	for _, check := range checks {
		failed = failed || !check.OK
	}
	if *format == "json" {
		if json.NewEncoder(stdout).Encode(map[string]any{"reviewer": profile.Kind, "ok": !failed, "checks": checks}) != nil {
			return 3
		}
	} else {
		t := term.New(stdout)
		t.Heading("diffuse doctor")
		for _, check := range checks {
			if check.OK {
				t.OK(check.Name, term.Text(check.Detail))
			} else {
				t.Fail(check.Name, term.Text(check.Detail))
			}
		}
		t.Blank()
		if failed {
			t.Say("Something needs attention (see above).")
		} else {
			t.Say("Everything is ready.")
		}
		t.Blank()
	}
	if failed {
		return 1
	}
	return 0
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
