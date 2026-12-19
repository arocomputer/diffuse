// Package manage handles provider setup and local installation commands.
package manage

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
)

// Run dispatches management commands with the command name in args[0].
func Run(args []string, stdout, stderr io.Writer) int {
	rest := args[1:]
	switch args[0] {
	case "settings":
		return settings(rest, stdout, stderr)
	case "login", "logout":
		return account(args[0], rest, stdout, stderr)
	case "setup":
		return setup(rest, stdout, stderr)
	case "doctor":
		return doctor(rest, stdout, stderr)
	case "update":
		return update(rest, stdout, stderr)
	case "uninstall":
		return uninstall(rest, stdout, stderr)
	case "paths":
		return paths(rest, stdout, stderr)
	}
	fmt.Fprintln(stderr, "diffuse: unsupported command; use 'diffuse help'")
	return 2
}

func setup(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	provider := flags.String("provider", "", providerIDs()+" or custom (your own Chat Completions URL)")
	model := flags.String("model", "", "model name (optional when the provider has a default)")
	endpoint := flags.String("endpoint", "", "with --provider custom: the Chat Completions URL")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse setup: unexpected argument")
		return 2
	}
	t := term.New(out)
	reader := bufio.NewReader(term.Input)
	ask := func(question string) string {
		t.Prompt(question)
		line, _ := reader.ReadString('\n')
		return strings.TrimSpace(line)
	}
	profile := config.Settings{Provider: *provider, Model: *model, Endpoint: *endpoint}
	if *provider == "" {
		if !term.Interactive() || *endpoint != "" {
			fmt.Fprintln(stderr, "diffuse setup: pass --provider ("+providerIDs()+" or custom)")
			return 2
		}
		t.Header("Setup")
		var err error
		if profile, err = chooseProvider(terminalPicker(t), ask, *model); err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 130
		}
	}
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 3
	}
	current, err := config.Load(path)
	if err != nil {
		if _, exists := os.Lstat(path); !os.IsNotExist(exists) {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 2
		}
	} else {
		profile.Schema = current.Schema
		profile.Repositories, profile.CodeMode = current.Repositories, current.CodeMode
		profile.ReviewModels, profile.Models, profile.Timeout = current.ReviewModels, current.Models, current.Timeout
	}
	resolved, err := profile.Resolve()
	if err == nil {
		_, err = harness.FromSettings(resolved, "")
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	profile.Model = resolved.Model
	if err := config.Save(path, profile); err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	label := "Ready"
	if resolved.NeedsKey() {
		key, source, err := resolved.Credential()
		if t.Interactive() && (key == "" || err != nil) {
			label = "Configured"
		}
		if err != nil {
			t.Warn("Cannot read saved key", err.Error())
		} else if key == "" && resolved.Provider == config.ChatGPT {
			t.Warn(source, "")
		} else if key == "" {
			t.Warn(source, "export "+resolved.APIKeyEnv+" to use an environment key")
		} else {
			t.OK(source, "")
		}
	}
	t.OK(label, reviewerLabel(t, resolved))
	t.Blank()
	t.Say("%s  %s", t.Code("diffuse review --dry-run"), t.Dim("Preview files and destination"))
	t.Blank()
	return 0
}

func reviewerLabel(t *term.Term, s config.Settings) string {
	if !t.Interactive() {
		return ReviewerName(s)
	}
	label := s.Provider + "/" + term.Text(s.Model)
	if s.Provider == config.Custom {
		label += " · " + term.Text(s.Endpoint)
	}
	return label
}

func providerIDs() string {
	var ids []string
	for _, p := range config.All() {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

// ReviewerName identifies the effective destination without showing credentials.
func ReviewerName(s config.Settings) string {
	provider := s.Provider
	if provider == config.Custom {
		provider += " · " + term.Text(s.Endpoint)
	}
	return "diffuse · " + provider + " · model " + term.Text(s.Model)
}
