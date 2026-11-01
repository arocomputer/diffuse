package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/agent"
	"github.com/arocomputer/diffuse/src/backend"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/runner"
)

// input is where prompts read answers; tests replace it.
var input io.Reader = os.Stdin

// initCommand is the scriptable, low-level way to write a named execution profile to
// config.toml; `diffuse setup` is the guided way and also installs and signs in the
// managed agents. It never asks for or stores a provider key: a profile names an
// environment variable.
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
	if _, _, err := file.Resolve(func(string) string { return "" }, *name); err != nil {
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
		_, profile, _ := file.Resolve(os.Getenv, *name)
		fmt.Fprintf(stdout, "Export your API key as %s, then run 'diffuse review'.\n", profile.APIKeyEnv)
	case "claude", "codex":
		fmt.Fprintf(stdout, "Run 'diffuse setup --reviewer %s' to install and sign in Diffuse's own copy, then 'diffuse review'.\n", *kind)
		if _, profile, err := file.Resolve(os.Getenv, *name); err == nil {
			if settings, err := backend.AgentConfig(*name, profile, 0); err == nil {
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
