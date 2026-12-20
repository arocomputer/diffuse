package manage

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"

	"aro.computer/ai/credentials"
	"github.com/arocomputer/diffuse/src/cli/service"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/home"
)

type check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// doctor keeps named provider checks isolated from machine diagnostics.
func doctor(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse doctor [flags] [provider]\nChecks the reviewer without calling a model.")
		flags.PrintDefaults()
	}
	online := flags.Bool("online", false, "verify provider access and connected GitHub repositories without model calls")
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
		if !ok || p.Local || p.ID == config.ChatGPT || p.ID == config.Claude {
			fmt.Fprintln(stderr, "diffuse doctor: choose an API key provider")
			return 2
		}
		profile, err = (config.Settings{Provider: p.ID}).Resolve()
	} else {
		profile, err = config.Current()
	}
	if err != nil {
		if *format == "json" {
			if writeDoctor(stdout, false, []check{{Name: "configuration", Detail: err.Error()}}) != nil {
				return 3
			}
		} else {
			fmt.Fprintln(stderr, "diffuse doctor:", term.Text(err.Error()))
		}
		return 2
	}
	base, err := home.Dir()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse doctor:", err)
		return 2
	}
	dir := home.GitHubDir(base)
	var repos []string
	var registrationErr error
	if flags.NArg() == 0 {
		repos, registrationErr = runner.Repositories(dir)
	}
	canVerify := profile.Provider != config.ChatGPT && profile.NeedsKey() && profile.Provider != config.Custom && profile.Provider != "opencode"
	if *online && !canVerify && len(repos) == 0 {
		fmt.Fprintln(stderr, "diffuse doctor: --online requires a provider with an API key verification endpoint")
		return 2
	}
	t := term.New(stdout)
	if *format == "json" {
		t = term.New(io.Discard)
	}
	t.Header("Doctor")
	checks := []check{{Name: "reviewer", OK: true, Detail: ReviewerName(profile)}}
	key, detail, keyErr := profile.Credential()
	client, err := harness.FromSettings(profile, key)
	checks = append(checks, check{Name: "endpoint and model", OK: err == nil, Detail: cmp.Or(errorText(err), term.Text(profile.Endpoint)+", model "+term.Text(profile.Model))})
	if profile.Provider == config.Claude && keyErr == nil {
		detail, keyErr = harness.CheckAgent(context.Background())
	}
	if keyErr != nil {
		detail = keyErr.Error()
	} else if key == "" && !profile.NeedsKey() && profile.Provider != config.Claude {
		detail += " (fine for a local server)"
	}
	name := "api key"
	if profile.Provider == config.ChatGPT || profile.Provider == config.Claude {
		name = "subscription"
	}
	checks = append(checks, check{Name: name, OK: keyErr == nil && (key != "" || !profile.NeedsKey()), Detail: detail})
	if err == nil {
		checks = append(checks, check{Name: "review tools", OK: true, Detail: client.Profile().Tools})
	}
	if *online && canVerify && keyErr == nil && key != "" {
		stop := t.Working("Checking provider access")
		err := credentials.Verify(context.Background(), profile.Provider, key)
		stop()
		checks = append(checks, check{Name: "provider access", OK: err == nil, Detail: cmp.Or(errorText(err), "key accepted, model access untested")})
	}
	if flags.NArg() == 0 {
		if pending := pendingMigration(base); len(pending) > 0 {
			checks = append(checks, check{"migration", false, "Pending · " + strings.Join(pending, ", ")})
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if root, _, err := capture.Locate(ctx, "."); err == nil {
			err = capture.CheckRepository(ctx, root)
			checks = append(checks, check{"context", err == nil, cmp.Or(errorText(err), "Repository configuration checked at HEAD")})
		}
		cancel()
		m := profile.ReviewModels
		seen := map[string]bool{profile.Provider + "/" + profile.Model: true}
		for _, id := range append([]string{m.Medium, m.Deep, m.Verification}, m.Alternates...) {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			selected, err := profile.ForModel(id)
			if err == nil {
				_, err = harness.Connect(selected)
			}
			description := id
			if err != nil {
				description += " · " + err.Error()
			}
			checks = append(checks, check{"model", err == nil, description})
		}
		checks = append(checks, versionCheck("git"), storageCheck(base))
		if registrationErr != nil {
			checks = append(checks, check{"registration", false, registrationErr.Error()})
		} else if len(repos) > 0 {
			checks = append(checks, watchChecks(base, dir)...)
			if *online {
				if !canVerify {
					checks = append(checks, check{"provider access", true, "Skipped · provider has no key check"})
				}
				stop := t.Working("Checking GitHub access")
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				err := runner.CheckAccess(ctx, dir)
				cancel()
				stop()
				checks = append(checks, check{"GitHub access", err == nil, cmp.Or(errorText(err), "Repository access and App exchange verified")})
			}
		}
	}
	failed := false
	for _, check := range checks {
		failed = failed || !check.OK
	}
	if *format == "json" {
		if writeDoctor(stdout, !failed, checks) != nil {
			return 3
		}
	} else {
		printChecks(t, checks, profile, key == "")
	}
	if failed {
		return 1
	}
	return 0
}

func writeDoctor(w io.Writer, ok bool, checks []check) error {
	return json.NewEncoder(w).Encode(map[string]any{"reviewer": "diffuse", "ok": ok, "checks": checks})
}

func printChecks(t *term.Term, checks []check, profile config.Settings, noKey bool) {
	for _, check := range checks {
		label, detail := check.Name, term.Text(check.Detail)
		if t.Interactive() {
			switch check.Name {
			case "git":
				t.Heading("Runtime")
				label = "Git"
			case "context":
				label = "Context"
			case "migration":
				label = "Upgrade"
			case "storage":
				label = "Storage"
				detail = term.Text(compactPath(check.Detail))
			case "service", "registration":
				t.Heading("Automatic reviews")
				label = "Service"
			case "polls":
				label = "Activity"
			case "model":
				label = "Model"
			case "reviewer":
				label, detail = "Model", profile.Provider+"/"+term.Text(profile.Model)
			case "endpoint and model":
				label = "Endpoint"
				if check.OK {
					detail = term.Text(profile.Endpoint)
				}
			case "review tools":
				label = "Tools"
				detail = strings.ReplaceAll(detail, ", ", " · ")
			case "api key", "subscription":
				label = "Account"
				if check.OK && noKey && profile.Provider != config.Claude {
					detail = "Local · no key required"
				}
			case "provider access":
				label = "Access"
			}
			label = fmt.Sprintf("%-8s", label)
			if width := t.Width(); width > 0 {
				pad := term.Cells(label) + 7
				if width-pad < 20 {
					pad = 6
					detail = "\n" + detail
				}
				detail = strings.ReplaceAll(ansi.Wrap(detail, max(1, width-pad), "/"), "\n", "\n"+strings.Repeat(" ", pad))
			}
		}
		if check.Name == "provider access" && strings.HasPrefix(check.Detail, "Skipped") {
			t.Warn(label, detail)
		} else if check.OK {
			t.OK(label, detail)
		} else {
			t.Fail(label, detail)
		}
	}
	t.Blank()
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// versionCheck runs outside the checkout without inheriting provider keys.
func versionCheck(name string) check {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, "--version")
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	data, err := cmd.Output()
	if err != nil {
		return check{name, false, "Install " + name + " and check PATH"}
	}
	return check{name, true, strings.TrimPrefix(strings.TrimSpace(string(data)), "git version ")}
}

func storageCheck(base string) check {
	path := base
	for {
		info, err := os.Stat(path)
		if os.IsNotExist(err) && filepath.Dir(path) != path {
			path = filepath.Dir(path)
			continue
		}
		if err != nil || !info.IsDir() || unix.Access(path, unix.W_OK|unix.X_OK) != nil {
			return check{"storage", false, "Check write permissions for " + base}
		}
		return check{"storage", true, base}
	}
}

func watchChecks(base, dir string) []check {
	enabled, err := service.Enabled(base)
	if err != nil {
		return []check{{"service", false, err.Error()}}
	}
	running, err := service.Running(base)
	if err != nil {
		return []check{{"service", false, err.Error()}}
	}
	if !running && !enabled {
		return []check{{"service", true, "Stopped"}}
	}
	if !running {
		return []check{{"service", false, "Unavailable · check diffuse logs"}}
	}
	if enabled {
		if err := service.CheckBinary(base); err != nil {
			return []check{{"service", false, err.Error()}}
		}
	}
	checks := []check{{"service", true, "Running"}}
	a, err := runner.ReadActivity(dir)
	switch {
	case err != nil:
		checks = append(checks, check{"polls", false, err.Error()})
	case a.Resume.After(time.Now()):
		checks = append(checks, check{"polls", false, "GitHub rate limit until " + a.Resume.Format(time.RFC3339)})
	case a.Unhealthy(time.Now()):
		description := "Check diffuse logs"
		for _, state := range a.Problems {
			if state == "Failed" {
				description = "Review failed · stop with diffuse down before retrying with diffuse up --once"
				break
			}
			description = "Retry pending · check diffuse logs"
		}
		checks = append(checks, check{"polls", false, description})
	case !a.Updated.IsZero():
		checks = append(checks, check{"polls", true, "Last update " + a.Updated.Format(time.RFC3339)})
	}
	return checks
}

// pendingMigration only inspects file names. A retained TOML backup is expected.
func pendingMigration(base string) []string {
	var pending []string
	for _, name := range []string{"config.toml", "reviews", "rules.md", "chatgpt.key", "watch", "cache", "videos"} {
		if name == "config.toml" {
			if _, err := os.Lstat(filepath.Join(base, "config.json")); err == nil {
				continue
			}
		}
		if _, err := os.Lstat(filepath.Join(base, name)); err == nil {
			pending = append(pending, name)
		}
	}
	return pending
}
