package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/agent"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/home"
	"github.com/arocomputer/diffuse/src/runner"
)

// input is where `init` reads missing answers; tests replace it.
var input io.Reader = os.Stdin

// durationText renders a flag duration for config resolution; zero means unset.
func durationText(d time.Duration) string {
	if d == 0 {
		return ""
	}
	return d.String()
}

// newInvestigator resolves the selected profile (flags over environment over file)
// and builds its API client or agent adapter. Nothing is captured or disclosed
// before this succeeds.
func newInvestigator(overrides config.Overrides) (engine.Investigator, config.Profile, error) {
	name, profile, err := resolveProfile(overrides)
	if err != nil {
		return nil, profile, err
	}
	var timeout time.Duration
	if profile.Timeout != "" {
		if timeout, err = time.ParseDuration(profile.Timeout); err != nil {
			return nil, profile, fmt.Errorf("timeout %q is not a duration like 5m", profile.Timeout)
		}
	}
	if protocol, isAPI := map[string]string{"api": runner.Chat, "anthropic": runner.Messages, "openai": runner.Responses}[profile.Kind]; isAPI {
		key := os.Getenv(profile.APIKeyEnv)
		if key == "" && (profile.Kind == "anthropic" || profile.Kind == "openai") {
			return nil, profile, fmt.Errorf("%s is not set; export your %s API key", profile.APIKeyEnv, profile.Kind)
		}
		client, err := runner.New(runner.Config{Protocol: protocol, Endpoint: profile.Endpoint, Model: profile.Model, APIKey: key, MaxRequests: profile.MaxRequests, MaxToolCalls: profile.MaxToolCalls, MaxCompletionTokens: profile.MaxCompletionTokens, Timeout: timeout})
		if err != nil {
			return nil, profile, err
		}
		return client, profile, nil
	}
	settings, err := agentConfig(name, profile, timeout)
	if err != nil {
		return nil, profile, err
	}
	client, err := agent.New(settings)
	if err != nil {
		return nil, profile, err
	}
	return client, profile, nil
}

func resolveProfile(overrides config.Overrides) (string, config.Profile, error) {
	path, err := config.Path()
	if err != nil {
		return "", config.Profile{}, err
	}
	file, err := config.Load(path)
	if err != nil {
		return "", config.Profile{}, err
	}
	return file.Resolve(os.Getenv, overrides)
}

// agentConfig maps a profile to adapter settings. The agent's private home, where
// its login lives, is ~/.diffuse/agents/<profile>.
func agentConfig(name string, profile config.Profile, timeout time.Duration) (agent.Config, error) {
	directory, err := home.Dir()
	if err != nil {
		return agent.Config{}, err
	}
	return agent.Config{Kind: profile.Kind, Executable: profile.Executable, Argv: profile.Command, Model: profile.Model, Home: filepath.Join(directory, "agents", name), PassEnv: profile.PassEnv, Sandbox: profile.Sandbox, Timeout: timeout}, nil
}

// loginCommand signs an agent profile in through the vendor's own flow.
func loginCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse login [PROFILE] [-- vendor sign-in arguments]")
		flags.PrintDefaults()
	}
	positional, err := parseInterspersed(flags, args)
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	selected, vendor := "", []string(nil)
	if len(positional) > 0 {
		selected, vendor = positional[0], positional[1:]
	}
	name, profile, err := resolveProfile(config.Overrides{Profile: selected})
	if err != nil {
		fmt.Fprintln(stderr, "diffuse login:", err)
		return 2
	}
	settings, err := agentConfig(name, profile, 0)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse login:", err)
		return 3
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := agent.Login(ctx, settings, vendor, input, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "diffuse login:", err)
		return 1
	}
	return 0
}

// initCommand writes one execution profile to config.toml, prompting for what an
// api profile's flags leave out. It never asks for or stores a provider key or an
// agent login: a profile names an environment variable, and `diffuse login` lets
// the vendor's own flow store the agent's credential.
func initCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("name", "", "profile name (default: the kind, or \"default\" for api)")
	kind := flags.String("kind", "api", "api (Chat Completions endpoint), anthropic, openai, claude, codex or command")
	endpoint := flags.String("endpoint", "", "api: exact Chat Completions URL")
	model := flags.String("model", "", "model identifier (required for api, optional for agents)")
	keyEnv := flags.String("api-key-env", "", "api: environment variable holding the provider key (default "+config.DefaultAPIKeyEnv+")")
	command := flags.String("command", "", "command: the agent command as a JSON array, e.g. '[\"my-agent\",\"--review\"]'")
	sandbox := flags.String("sandbox", "", "agents: bwrap (default when installed) or none (no isolation)")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse init: unexpected positional argument")
		return 2
	}
	if *name == "" {
		*name = *kind
		if *kind == "api" {
			*name = "default"
		}
	}
	reader := bufio.NewReader(input)
	ask := func(value *string, prompt string, kinds ...string) {
		if *value != "" || !slices.Contains(kinds, *kind) {
			return
		}
		fmt.Fprintf(stderr, "%s: ", prompt)
		line, _ := reader.ReadString('\n')
		*value = strings.TrimSpace(line)
	}
	ask(endpoint, "Chat Completions URL (e.g. http://127.0.0.1:8000/v1/chat/completions)", "api")
	ask(model, "Model identifier", "api", "anthropic", "openai")
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse init:", err)
		return 3
	}
	file, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse init:", err)
		return 3
	}
	prefix := "profile." + *name + "."
	for key, value := range map[string]string{"kind": *kind, "endpoint": *endpoint, "model": *model, "api_key_env": *keyEnv, "command": *command, "sandbox": *sandbox} {
		if value == "" {
			continue
		}
		if err := file.Set(prefix+key, value); err != nil {
			fmt.Fprintln(stderr, "diffuse init:", err)
			return 2
		}
	}
	if file.DefaultProfile == "" {
		file.DefaultProfile = *name
	}
	// Validate the result the way `review` will before writing anything.
	if _, _, err := file.Resolve(func(string) string { return "" }, config.Overrides{Profile: *name}); err != nil {
		fmt.Fprintln(stderr, "diffuse init:", err)
		return 2
	}
	if *kind == "api" {
		if _, err := runner.New(runner.Config{Endpoint: *endpoint, Model: *model}); err != nil {
			fmt.Fprintln(stderr, "diffuse init:", err)
			return 2
		}
	}
	if err := config.Save(path, file); err != nil {
		fmt.Fprintln(stderr, "diffuse init:", err)
		return 3
	}
	fmt.Fprintf(stdout, "Wrote profile %q to %s\n", *name, path)
	switch *kind {
	case "api":
		fmt.Fprintf(stdout, "Set the provider key in %s, then run 'diffuse review'.\n", firstNonEmpty(*keyEnv, config.DefaultAPIKeyEnv))
	case "anthropic", "openai":
		_, profile, _ := file.Resolve(os.Getenv, config.Overrides{Profile: *name})
		fmt.Fprintf(stdout, "Export your API key as %s, then run 'diffuse review'.\n", profile.APIKeyEnv)
	case "claude", "codex":
		fmt.Fprintf(stdout, "Run 'diffuse login %s' to sign the agent in, then 'diffuse review'.\n", *name)
		if _, profile, err := file.Resolve(os.Getenv, config.Overrides{Profile: *name}); err == nil {
			if settings, err := agentConfig(*name, profile, 0); err == nil {
				if _, err := agent.New(settings); err != nil {
					fmt.Fprintln(stderr, "Warning:", err)
				}
			}
		}
	default:
		fmt.Fprintln(stdout, "Run 'diffuse review' to use it.")
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// settingsCommand lists and edits config.toml: list, get, set, unset and path.
func settingsCommand(args []string, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "usage: diffuse settings list | get KEY | set KEY VALUE | unset KEY | path")
		return 2
	}
	if len(args) == 0 {
		return usage()
	}
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse settings:", err)
		return 3
	}
	file, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse settings:", err)
		return 3
	}
	save := func() int {
		if err := config.Save(path, file); err != nil {
			fmt.Fprintln(stderr, "diffuse settings:", err)
			return 2
		}
		return 0
	}
	switch {
	case args[0] == "path" && len(args) == 1:
		fmt.Fprintln(stdout, path)
	case args[0] == "list" && len(args) == 1:
		for _, line := range file.Keys() {
			fmt.Fprintln(stdout, line)
		}
	case args[0] == "get" && len(args) == 2:
		value, ok, err := file.Get(args[1])
		if err != nil {
			fmt.Fprintln(stderr, "diffuse settings:", err)
			return 2
		}
		if !ok {
			return 1
		}
		fmt.Fprintln(stdout, value)
	case args[0] == "set" && len(args) == 3:
		if err := file.Set(args[1], args[2]); err != nil {
			fmt.Fprintln(stderr, "diffuse settings:", err)
			return 2
		}
		return save()
	case args[0] == "unset" && len(args) == 2:
		if err := file.Unset(args[1]); err != nil {
			fmt.Fprintln(stderr, "diffuse settings:", err)
			return 2
		}
		return save()
	default:
		return usage()
	}
	return 0
}
