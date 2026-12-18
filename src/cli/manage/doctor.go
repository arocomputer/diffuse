package manage

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/arocomputer/ai/go/credentials"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
)

// doctor only contacts the provider when explicitly requested.
func doctor(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse doctor [flags] [provider]\nChecks the reviewer without calling a model.")
		flags.PrintDefaults()
	}
	online := flags.Bool("online", false, "verify a hosted API key without running a model")
	format := flags.String("format", "text", "output format: text or json")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 || (*format != "text" && *format != "json") {
		fmt.Fprintln(stderr, "diffuse doctor: invalid arguments; use 'diffuse doctor --help'")
		return 2
	}
	var profile config.Settings
	var err error
	if flags.NArg() == 1 {
		p, ok := config.Find(flags.Arg(0))
		if !ok || p.Local || p.ID == config.ChatGPT {
			fmt.Fprintln(stderr, "diffuse doctor: choose an API key provider")
			return 2
		}
		profile, err = (config.Settings{Provider: p.ID}).Resolve()
	} else {
		profile, err = config.Current()
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse doctor:", err)
		return 2
	}
	if *online && (profile.Provider == config.ChatGPT || !profile.NeedsKey() || profile.Provider == config.Custom || profile.Provider == "opencode") {
		fmt.Fprintln(stderr, "diffuse doctor: --online requires a provider with an API key verification endpoint")
		return 2
	}
	t := term.New(stdout)
	if *format == "json" {
		t = term.New(io.Discard)
	}
	t.Header("doctor")
	type check struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	checks := []check{{Name: "reviewer", OK: true, Detail: ReviewerName(profile)}}
	key, detail, keyErr := profile.Credential()
	client, err := harness.FromSettings(profile, key)
	checks = append(checks, check{Name: "endpoint and model", OK: err == nil, Detail: cmp.Or(errorText(err), term.Text(profile.Endpoint)+", model "+term.Text(profile.Model))})
	if keyErr != nil {
		detail = keyErr.Error()
	} else if key == "" && !profile.NeedsKey() {
		detail += " (fine for a local server)"
	}
	name := "api key"
	if profile.Provider == config.ChatGPT {
		name = "subscription"
	}
	checks = append(checks, check{Name: name, OK: keyErr == nil && (key != "" || !profile.NeedsKey()), Detail: detail})
	if err == nil {
		checks = append(checks, check{Name: "review tools", OK: true, Detail: client.Profile().Tools})
	}
	if *online && keyErr == nil && key != "" {
		stop := t.Working("Checking provider access")
		err := credentials.Verify(context.Background(), profile.Provider, key)
		stop()
		checks = append(checks, check{Name: "provider access", OK: err == nil, Detail: cmp.Or(errorText(err), "key accepted, model access untested")})
	}
	failed := false
	for _, check := range checks {
		failed = failed || !check.OK
	}
	if *format == "json" {
		if json.NewEncoder(stdout).Encode(map[string]any{"reviewer": "diffuse", "ok": !failed, "checks": checks}) != nil {
			return 3
		}
	} else {
		for _, check := range checks {
			label, detail := check.Name, term.Text(check.Detail)
			if t.Interactive() {
				switch check.Name {
				case "reviewer":
					label, detail = "Model", profile.Provider+"/"+term.Text(profile.Model)
				case "endpoint and model":
					label = "Endpoint"
					if check.OK {
						detail = term.Text(profile.Endpoint)
					}
				case "review tools":
					label = "Tools"
				case "api key", "subscription":
					label = "Account"
					if check.OK && key == "" {
						detail = "Local · no key required"
					}
				case "provider access":
					label = "Access"
				}
				label = fmt.Sprintf("%-8s", label)
			}
			if check.OK {
				t.OK(label, detail)
			} else {
				t.Fail(label, detail)
			}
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
