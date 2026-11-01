// Package agents owns the reviewers and what wires them: the diffuse reviewer
// (diffuse_*.go, a bounded model loop over the frozen source), the Claude Code and
// Codex reviewers (vendor_*.go and sandbox.go, the vendor CLI as a sandboxed child
// process), Diffuse's pinned copies of those CLIs (managed.go), the review tools a
// model works with (tools_*.go) and select.go, where the reviewer configured in
// ~/.diffuse/config.toml becomes a running engine.Investigator, so the command line
// and the evaluation tooling mean the same thing by the same settings. It must not
// decide what is true (engine.ValidateReport does), touch Git or the operator's
// repository, or let one reviewer use another's unexported identifiers; ./x check
// enforces the last.
package agents

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/store"
)

// Resolve loads the configuration and returns the reviewer's settings with defaults
// filled in, or store.ErrNotConfigured if none has been chosen.
func Resolve() (store.Settings, error) {
	path, err := store.Path()
	if err != nil {
		return store.Settings{}, err
	}
	settings, err := store.Load(path)
	if err != nil {
		return store.Settings{}, err
	}
	return settings.Resolve()
}

// Open builds the configured reviewer. Nothing is captured or disclosed before this
// succeeds, so a missing key or sign-in fails early and cheaply.
func Open() (engine.Investigator, store.Settings, error) {
	settings, err := Resolve()
	if err != nil {
		return nil, settings, err
	}
	timeout, err := Timeout(settings)
	if err != nil {
		return nil, settings, err
	}
	if settings.Kind == "diffuse" {
		key := os.Getenv(settings.APIKeyEnv)
		if key == "" && NeedsKey(settings) {
			return nil, settings, fmt.Errorf("%s is not set; export your %s key", settings.APIKeyEnv, settings.Provider)
		}
		client, err := NewDiffuse(DiffuseConfig{Protocol: settings.Protocol, Endpoint: settings.Endpoint, Model: settings.Model, APIKey: key, MaxRequests: settings.MaxRequests, MaxToolCalls: settings.MaxToolCalls, MaxCompletionTokens: settings.MaxCompletionTokens, Timeout: timeout})
		if err != nil {
			return nil, settings, err
		}
		return client, settings, nil
	}
	if settings.Executable == "" {
		switch {
		case Installed(settings.Kind) == "":
			return nil, settings, fmt.Errorf("%s is not installed; run 'diffuse setup'", Label(settings.Kind))
		case !Complete(settings.Kind):
			return nil, settings, fmt.Errorf("%s is missing a file it needs; run 'diffuse update'", Label(settings.Kind))
		}
	}
	agentConfig, err := VendorConfigFor(settings, timeout)
	if err != nil {
		return nil, settings, err
	}
	client, err := NewVendor(agentConfig)
	if err != nil {
		return nil, settings, err
	}
	return client, settings, nil
}

// NeedsKey reports whether the diffuse reviewer must have its key variable set: a
// hosted provider does, a local one does not, and a custom endpoint does unless it is
// on a loopback address.
func NeedsKey(settings store.Settings) bool {
	if preset, ok := store.Find(settings.Provider); ok {
		return !preset.Local
	}
	u, err := url.Parse(settings.Endpoint)
	if err != nil {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip == nil || !ip.IsLoopback()
}

// Timeout parses the optional time budget; zero means the adapter default.
func Timeout(settings store.Settings) (time.Duration, error) {
	if settings.Timeout == "" {
		return 0, nil
	}
	timeout, err := time.ParseDuration(settings.Timeout)
	if err != nil {
		return 0, fmt.Errorf("timeout %q is not a duration like 5m", settings.Timeout)
	}
	return timeout, nil
}

// VendorConfigFor maps the settings of a claude or codex reviewer to adapter settings. It
// runs Diffuse's own managed copy (see managed.go) with that agent's directory as
// HOME, so its sign-in is separate from any agent you installed yourself.
func VendorConfigFor(settings store.Settings, timeout time.Duration) (VendorConfig, error) {
	if !Known(settings.Kind) {
		return VendorConfig{}, fmt.Errorf("%q is not an agent reviewer", settings.Kind)
	}
	dir, err := Dir(settings.Kind)
	if err != nil {
		return VendorConfig{}, err
	}
	executable := settings.Executable
	if executable == "" {
		if executable, err = Executable(settings.Kind); err != nil {
			return VendorConfig{}, err
		}
	}
	return VendorConfig{Kind: settings.Kind, Executable: executable, Model: settings.Model, Home: dir, PassEnv: settings.PassEnv, Sandbox: settings.Sandbox, Timeout: timeout}, nil
}
