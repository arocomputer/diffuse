package manage

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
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
	profile, err := config.Current()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse doctor:", err)
		return 2
	}
	type check struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	checks := []check{{Name: "reviewer", OK: true, Detail: ReviewerName(profile)}}
	client, err := harness.FromSettings(profile, os.Getenv(profile.APIKeyEnv))
	checks = append(checks, check{Name: "endpoint and model", OK: err == nil, Detail: cmp.Or(errorText(err), term.Text(profile.Endpoint)+", model "+term.Text(profile.Model))})
	key := os.Getenv(profile.APIKeyEnv) != ""
	required := profile.NeedsKey()
	detail := profile.APIKeyEnv + " is set"
	if !key {
		detail = profile.APIKeyEnv + " is not set"
		if !required {
			detail += " (fine for a local server)"
		}
	}
	checks = append(checks, check{Name: "api key", OK: key || !required, Detail: detail})
	if err == nil {
		checks = append(checks, check{Name: "review tools", OK: true, Detail: client.Profile().Tools})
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
