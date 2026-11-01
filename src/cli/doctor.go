package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/arocomputer/diffuse/src/agent"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/reviewer"
	"github.com/arocomputer/diffuse/src/ui"
)

// doctorCommand checks that the reviewer can run, without calling a model or sending any
// source anywhere. It exits 1 when any check fails, so a script can gate on it.
func doctorCommand(args []string, stdout, stderr io.Writer) int {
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
	profile, err := reviewer.Resolve()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse doctor:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	checks := []agent.Check{{Name: "reviewer", OK: true, Detail: reviewerName(profile)}}
	switch profile.Kind {
	case "claude", "codex":
		if managed.Known(profile.Kind) && profile.Executable == "" {
			label := managed.Label(profile.Kind)
			switch installed := managed.Installed(profile.Kind); {
			case installed == "":
				checks = append(checks, agent.Check{Name: "installed", OK: false, Detail: label + " is not installed; run 'diffuse setup'"})
			case !managed.Complete(profile.Kind):
				checks = append(checks, agent.Check{Name: "installed", OK: false, Detail: label + " " + installed + " is missing a file it needs; run 'diffuse update'"})
			case managed.Current(profile.Kind):
				checks = append(checks, agent.Check{Name: "installed", OK: true, Detail: label + " " + installed + " (Diffuse's own copy, up to date)"})
			default:
				checks = append(checks, agent.Check{Name: "installed", OK: true, Detail: fmt.Sprintf("%s %s; this Diffuse is pinned to %s, run 'diffuse update'", label, installed, managed.Version(profile.Kind))})
			}
			if !managed.Complete(profile.Kind) {
				break
			}
		}
		settings, err := reviewer.AgentConfig(profile, 0)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse doctor:", err)
			return 3
		}
		checks = append(checks, agent.Doctor(ctx, settings)...)
	default:
		protocol := map[string]string{"api": harness.Chat, "anthropic": harness.Messages}[profile.Kind]
		_, err := harness.New(harness.Config{Protocol: protocol, Endpoint: profile.Endpoint, Model: profile.Model})
		checks = append(checks, agent.Check{Name: "endpoint and model", OK: err == nil, Detail: firstNonEmpty(errorText(err), terminalText(profile.Endpoint)+", model "+terminalText(profile.Model))})
		key := os.Getenv(profile.APIKeyEnv) != ""
		required := reviewer.NeedsKey(profile)
		detail := profile.APIKeyEnv + " is set"
		if !key {
			detail = profile.APIKeyEnv + " is not set"
			if !required {
				detail += " (fine for a local server)"
			}
		}
		checks = append(checks, agent.Check{Name: "api key", OK: key || !required, Detail: detail})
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
		term := ui.New(stdout)
		term.Heading("Diffuse doctor")
		for _, check := range checks {
			if check.OK {
				term.OK(check.Name, terminalText(check.Detail))
			} else {
				term.Fail(check.Name, terminalText(check.Detail))
			}
		}
		term.Blank()
		if failed {
			term.Say("Something needs attention (see above).")
		} else {
			term.Say("Everything is ready.")
		}
		term.Blank()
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

// reviewerName describes the configured reviewer in a sentence fragment.
func reviewerName(s config.Settings) string {
	switch s.Kind {
	case "claude", "codex":
		return managed.Label(s.Kind) + ", Diffuse's own copy"
	case "anthropic":
		return "Anthropic API, model " + s.Model
	}
	return terminalText(s.Endpoint) + ", model " + terminalText(s.Model)
}
