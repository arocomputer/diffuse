// Package backend turns the selected profile in ~/.diffuse/config.toml into
// something that can run a review: an API client or a sandboxed agent. The command
// line and the evaluation tooling both build their reviewer here, so a profile means
// the same thing everywhere.
package backend

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/arocomputer/diffuse/src/agent"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/home"
	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/runner"
)

// Resolve loads the configuration and returns the selected profile's name and settings.
// selected may be empty to use DIFFUSE_PROFILE or default_profile.
func Resolve(selected string) (string, config.Profile, error) {
	path, err := config.Path()
	if err != nil {
		return "", config.Profile{}, err
	}
	file, err := config.Load(path)
	if err != nil {
		return "", config.Profile{}, err
	}
	return file.Resolve(os.Getenv, selected)
}

// Open resolves the profile and builds its reviewer. Nothing is captured or disclosed
// before this succeeds, so a missing key or sign-in fails early and cheaply.
func Open(selected string) (engine.Investigator, config.Profile, error) {
	name, profile, err := Resolve(selected)
	if err != nil {
		return nil, profile, err
	}
	timeout, err := Timeout(profile)
	if err != nil {
		return nil, profile, err
	}
	if protocol, isAPI := map[string]string{"api": runner.Chat, "anthropic": runner.Messages}[profile.Kind]; isAPI {
		key := os.Getenv(profile.APIKeyEnv)
		if key == "" && NeedsKey(profile) {
			return nil, profile, fmt.Errorf("%s is not set; export your API key", profile.APIKeyEnv)
		}
		client, err := runner.New(runner.Config{Protocol: protocol, Endpoint: profile.Endpoint, Model: profile.Model, APIKey: key, MaxRequests: profile.MaxRequests, MaxToolCalls: profile.MaxToolCalls, MaxCompletionTokens: profile.MaxCompletionTokens, Timeout: timeout})
		if err != nil {
			return nil, profile, err
		}
		return client, profile, nil
	}
	if managed.Known(profile.Kind) && profile.Executable == "" && managed.Installed(profile.Kind) == "" {
		return nil, profile, fmt.Errorf("%s is not installed; run 'diffuse setup'", managed.Label(profile.Kind))
	}
	settings, err := AgentConfig(name, profile, timeout)
	if err != nil {
		return nil, profile, err
	}
	client, err := agent.New(settings)
	if err != nil {
		return nil, profile, err
	}
	return client, profile, nil
}

// NeedsKey reports whether a model-API profile must have its key variable set: any
// hosted endpoint does; a local server on a loopback address does not.
func NeedsKey(profile config.Profile) bool {
	u, err := url.Parse(profile.Endpoint)
	if err != nil {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return profile.Kind == "anthropic" || ip == nil || !ip.IsLoopback()
}

// Timeout parses the profile's optional time budget; zero means the adapter default.
func Timeout(profile config.Profile) (time.Duration, error) {
	if profile.Timeout == "" {
		return 0, nil
	}
	timeout, err := time.ParseDuration(profile.Timeout)
	if err != nil {
		return 0, fmt.Errorf("timeout %q is not a duration like 5m", profile.Timeout)
	}
	return timeout, nil
}

// AgentConfig maps a profile to adapter settings. Claude Code and Codex run Diffuse's
// own managed copy (see package managed) with its directory as HOME, so their sign-in
// is separate from any agent you installed yourself; a command profile gets
// ~/.diffuse/agents/<profile>.
func AgentConfig(name string, profile config.Profile, timeout time.Duration) (agent.Config, error) {
	executable, dir := profile.Executable, ""
	if managed.Known(profile.Kind) {
		var err error
		if dir, err = managed.Dir(profile.Kind); err != nil {
			return agent.Config{}, err
		}
		if executable == "" {
			if executable, err = managed.Executable(profile.Kind); err != nil {
				return agent.Config{}, err
			}
		}
	} else {
		directory, err := home.Dir()
		if err != nil {
			return agent.Config{}, err
		}
		dir = filepath.Join(directory, "agents", name)
	}
	return agent.Config{Kind: profile.Kind, Executable: executable, Argv: profile.Command, Model: profile.Model, Home: dir, PassEnv: profile.PassEnv, Sandbox: profile.Sandbox, Timeout: timeout}, nil
}
