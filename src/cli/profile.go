package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/config"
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

// newClient resolves the selected profile (flags over environment over file) and
// builds the model client. Nothing is captured or disclosed before this succeeds.
func newClient(overrides config.Overrides) (*runner.Client, error) {
	path, err := config.Path()
	if err != nil {
		return nil, err
	}
	file, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	_, profile, err := file.Resolve(os.Getenv, overrides)
	if err != nil {
		return nil, err
	}
	var timeout time.Duration
	if profile.Timeout != "" {
		if timeout, err = time.ParseDuration(profile.Timeout); err != nil {
			return nil, fmt.Errorf("timeout %q is not a duration like 5m", profile.Timeout)
		}
	}
	return runner.New(runner.Config{Endpoint: profile.Endpoint, Model: profile.Model, APIKey: os.Getenv(profile.APIKeyEnv), MaxRequests: profile.MaxRequests, MaxToolCalls: profile.MaxToolCalls, MaxCompletionTokens: profile.MaxCompletionTokens, Timeout: timeout})
}

// initCommand writes one execution profile to config.toml, prompting for what the
// flags leave out. It never asks for or stores a provider key, only the name of the
// environment variable that will hold it.
func initCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("name", "default", "profile name")
	endpoint := flags.String("endpoint", "", "exact Chat Completions URL")
	model := flags.String("model", "", "model identifier")
	keyEnv := flags.String("api-key-env", "", "environment variable holding the provider key (default "+config.DefaultAPIKeyEnv+")")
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
	reader := bufio.NewReader(input)
	ask := func(value *string, prompt string) {
		if *value != "" {
			return
		}
		fmt.Fprintf(stderr, "%s: ", prompt)
		line, _ := reader.ReadString('\n')
		*value = strings.TrimSpace(line)
	}
	ask(endpoint, "Chat Completions URL (e.g. http://127.0.0.1:8000/v1/chat/completions)")
	ask(model, "Model identifier")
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
	for key, value := range map[string]string{"endpoint": *endpoint, "model": *model, "api_key_env": *keyEnv} {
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
		fmt.Fprintln(stderr, "diffuse init: an endpoint and a model are required")
		return 2
	}
	if _, err := runner.New(runner.Config{Endpoint: *endpoint, Model: *model}); *endpoint != "" && *model != "" && err != nil {
		fmt.Fprintln(stderr, "diffuse init:", err)
		return 2
	}
	if err := config.Save(path, file); err != nil {
		fmt.Fprintln(stderr, "diffuse init:", err)
		return 3
	}
	fmt.Fprintf(stdout, "Wrote profile %q to %s\nSet the provider key in %s, then run 'diffuse review'.\n", *name, path, firstNonEmpty(*keyEnv, config.DefaultAPIKeyEnv))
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
