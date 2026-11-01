// Package reviewer turns the reviewer chosen in ~/.diffuse/config.toml into something
// that can run a review: an API client or a sandboxed agent. The command line and the
// evaluation tooling both build their reviewer here, so the settings mean the same
// thing everywhere.
package reviewer

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/arocomputer/diffuse/src/agent"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/managed"
)

// Resolve loads the configuration and returns the reviewer's settings with defaults
// filled in, or config.ErrNotConfigured if none has been chosen.
func Resolve() (config.Settings, error) {
	path, err := config.Path()
	if err != nil {
		return config.Settings{}, err
	}
	settings, err := config.Load(path)
	if err != nil {
		return config.Settings{}, err
	}
	return settings.Resolve()
}

// Open builds the configured reviewer. Nothing is captured or disclosed before this
// succeeds, so a missing key or sign-in fails early and cheaply.
func Open() (engine.Investigator, config.Settings, error) {
	settings, err := Resolve()
	if err != nil {
		return nil, settings, err
	}
	timeout, err := Timeout(settings)
	if err != nil {
		return nil, settings, err
	}
	if protocol, isAPI := map[string]string{"api": harness.Chat, "anthropic": harness.Messages}[settings.Kind]; isAPI {
		key := os.Getenv(settings.APIKeyEnv)
		if key == "" && NeedsKey(settings) {
			return nil, settings, fmt.Errorf("%s is not set; export your API key", settings.APIKeyEnv)
		}
		client, err := harness.New(harness.Config{Protocol: protocol, Endpoint: settings.Endpoint, Model: settings.Model, APIKey: key, MaxRequests: settings.MaxRequests, MaxToolCalls: settings.MaxToolCalls, MaxCompletionTokens: settings.MaxCompletionTokens, Timeout: timeout})
		if err != nil {
			return nil, settings, err
		}
		return client, settings, nil
	}
	if settings.Executable == "" {
		switch {
		case managed.Installed(settings.Kind) == "":
			return nil, settings, fmt.Errorf("%s is not installed; run 'diffuse setup'", managed.Label(settings.Kind))
		case !managed.Complete(settings.Kind):
			return nil, settings, fmt.Errorf("%s is missing a file it needs; run 'diffuse update'", managed.Label(settings.Kind))
		}
	}
	agentConfig, err := AgentConfig(settings, timeout)
	if err != nil {
		return nil, settings, err
	}
	client, err := agent.New(agentConfig)
	if err != nil {
		return nil, settings, err
	}
	return client, settings, nil
}

// NeedsKey reports whether an API reviewer must have its key variable set: any hosted
// endpoint does; a local server on a loopback address does not.
func NeedsKey(settings config.Settings) bool {
	u, err := url.Parse(settings.Endpoint)
	if err != nil {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return settings.Kind == "anthropic" || ip == nil || !ip.IsLoopback()
}

// Timeout parses the optional time budget; zero means the adapter default.
func Timeout(settings config.Settings) (time.Duration, error) {
	if settings.Timeout == "" {
		return 0, nil
	}
	timeout, err := time.ParseDuration(settings.Timeout)
	if err != nil {
		return 0, fmt.Errorf("timeout %q is not a duration like 5m", settings.Timeout)
	}
	return timeout, nil
}

// AgentConfig maps the settings of a claude or codex reviewer to adapter settings. It
// runs Diffuse's own managed copy (see package managed) with that agent's directory as
// HOME, so its sign-in is separate from any agent you installed yourself.
func AgentConfig(settings config.Settings, timeout time.Duration) (agent.Config, error) {
	if !managed.Known(settings.Kind) {
		return agent.Config{}, fmt.Errorf("%q is not an agent reviewer", settings.Kind)
	}
	dir, err := managed.Dir(settings.Kind)
	if err != nil {
		return agent.Config{}, err
	}
	executable := settings.Executable
	if executable == "" {
		if executable, err = managed.Executable(settings.Kind); err != nil {
			return agent.Config{}, err
		}
	}
	return agent.Config{Kind: settings.Kind, Executable: executable, Model: settings.Model, Home: dir, PassEnv: settings.PassEnv, Sandbox: settings.Sandbox, Timeout: timeout}, nil
}
