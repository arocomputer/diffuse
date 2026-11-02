// Package agents turns the reviewer configured in ~/.diffuse/config.toml into a running
// engine.Investigator, so the command line and the evaluation tooling mean the same
// thing by the same settings. It is the only code that knows all three reviewers: the
// diffuse reviewer (package diffuse, with the sandboxed shell where the host provides
// one) and the Claude Code and Codex agents (claude.Spec and codex.Spec, run by package
// share), whose managed copies under ~/.diffuse/agents it names and installs by kind.
// It must not decide what is true (report.Validate does) or touch Git or the
// operator's repository.
package agents

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/arocomputer/diffuse/src/agents/claude"
	"github.com/arocomputer/diffuse/src/agents/codex"
	"github.com/arocomputer/diffuse/src/agents/diffuse"
	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/agents/share/sandbox"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/store/config"
	"github.com/arocomputer/diffuse/src/store/home"
)

// specs are the agents Diffuse can run, by the kind named in the config.
var specs = map[string]share.Spec{"claude": claude.Spec(), "codex": codex.Spec()}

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
	if settings.Kind == "diffuse" {
		key := os.Getenv(settings.APIKeyEnv)
		if key == "" && NeedsKey(settings) {
			return nil, settings, fmt.Errorf("%s is not set; export your %s key", settings.APIKeyEnv, settings.Provider)
		}
		config := diffuse.Config{Protocol: settings.Protocol, Endpoint: settings.Endpoint, Model: settings.Model, APIKey: key, Timeout: timeout}
		// The sandboxed shell is offered only where it is proven to work; elsewhere the
		// reviewer keeps read and search over the frozen source.
		config.Shell, _ = Shell()
		client, err := diffuse.New(config)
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
	agentConfig, err := ConfigFor(settings, timeout)
	if err != nil {
		return nil, settings, err
	}
	client, err := share.NewRunner(agentConfig)
	if err != nil {
		return nil, settings, err
	}
	return client, settings, nil
}

// Family is the model family behind the configured reviewer, in capture.Author's terms:
// claude is capture.Anthropic, codex capture.OpenAI, and the diffuse reviewer goes by
// its provider (anthropic, openai or google; any other, a router or a custom endpoint
// included, is capture.Unknown). `review` compares it with the change's author hint.
func Family(settings config.Settings) string {
	switch settings.Kind {
	case "claude":
		return capture.Anthropic
	case "codex":
		return capture.OpenAI
	}
	switch settings.Provider {
	case capture.Anthropic, capture.OpenAI, capture.Google:
		return settings.Provider
	}
	return capture.Unknown
}

// Other returns a reviewer from a different family than the change's author when the
// configured one shares it: the other managed agent, installed and signed in, run with
// the configured sandbox, pass_env, timeout and verify, or ok false when there is none. The diffuse
// reviewer is never chosen this way, since it needs a provider and a key nobody set.
func Other(ctx context.Context, settings config.Settings, family string) (engine.Investigator, config.Settings, bool) {
	kind := map[string]string{capture.Anthropic: "codex", capture.OpenAI: "claude"}[family]
	if kind == "" || kind == settings.Kind || Installed(kind) == "" || !Complete(kind) {
		return nil, settings, false
	}
	other := config.Settings{Kind: kind, Sandbox: settings.Sandbox, PassEnv: settings.PassEnv, Timeout: settings.Timeout, Verify: settings.Verify}
	timeout, err := Timeout(other)
	if err != nil {
		return nil, settings, false
	}
	agentConfig, err := ConfigFor(other, timeout)
	if err != nil {
		return nil, settings, false
	}
	if ok, err := share.SignedIn(ctx, agentConfig); err != nil || !ok {
		return nil, settings, false
	}
	client, err := share.NewRunner(agentConfig)
	if err != nil {
		return nil, settings, false
	}
	return client, other, true
}

// Shell probes the sandbox the diffuse reviewer's bash tool runs in (bubblewrap on
// Linux), the way doctor does for an agent. The error says why it is unavailable, in
// which case the reviewer uses read and search instead.
func Shell() (*sandbox.Shell, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return sandbox.NewShell(ctx)
}

// NeedsKey reports whether the diffuse reviewer must have its key variable set: a
// hosted provider does, a local one does not, and a custom endpoint does unless it is
// on a loopback address.
func NeedsKey(settings config.Settings) bool {
	if preset, ok := config.Find(settings.Provider); ok {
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

// ConfigFor maps the settings of a claude or codex reviewer to the runner's
// configuration. It runs Diffuse's own managed copy with that agent's directory as
// HOME, so its sign-in is separate from any agent you installed yourself.
func ConfigFor(settings config.Settings, timeout time.Duration) (share.Config, error) {
	if !Known(settings.Kind) {
		return share.Config{}, fmt.Errorf("%q is not an agent reviewer", settings.Kind)
	}
	dir, err := Dir(settings.Kind)
	if err != nil {
		return share.Config{}, err
	}
	executable := settings.Executable
	if executable == "" {
		if executable, err = Executable(settings.Kind); err != nil {
			return share.Config{}, err
		}
	}
	return share.Config{Spec: specs[settings.Kind], Executable: executable, Model: settings.Model, Home: dir, PassEnv: settings.PassEnv, Sandbox: settings.Sandbox, Timeout: timeout}, nil
}

// Names lists the managed agents, sorted.
func Names() []string {
	names := make([]string, 0, len(specs))
	for name := range specs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Known reports whether name is a managed agent.
func Known(name string) bool { _, ok := specs[name]; return ok }

// Label is the agent's display name, such as "Claude Code".
func Label(name string) string { return specs[name].Label }

// Version is the version this Diffuse is pinned to.
func Version(name string) string { return specs[name].Version }

// Dir is the agent's private directory under ~/.diffuse/agents, which is also its HOME.
func Dir(name string) (string, error) {
	if !Known(name) {
		return "", fmt.Errorf("unknown agent %q", name)
	}
	base, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "agents", name), nil
}

// Executable is where the managed binary lives, whether or not it is installed yet.
func Executable(name string) (string, error) {
	dir, err := Dir(name)
	if err != nil {
		return "", err
	}
	return specs[name].Executable(dir), nil
}

// Installed reports the installed version, or "" if the agent is not installed.
func Installed(name string) string {
	dir, err := Dir(name)
	if err != nil {
		return ""
	}
	return specs[name].Installed(dir)
}

// Complete reports whether everything the agent needs to run is on disk; see
// share.Spec.Complete.
func Complete(name string) bool {
	dir, err := Dir(name)
	return err == nil && specs[name].Complete(dir)
}

// Current reports whether the installed copy is the version this Diffuse pins and is
// complete.
func Current(name string) bool {
	dir, err := Dir(name)
	return err == nil && specs[name].Current(dir)
}

// Supported reports whether a managed build exists for this machine.
func Supported(name string) bool { return specs[name].Supported() }

// Install downloads the pinned build into the agent's directory, verifying it; see
// share.Spec.Install.
func Install(ctx context.Context, name string, onProgress func(done, total int64)) error {
	dir, err := Dir(name)
	if err != nil {
		return err
	}
	return specs[name].Install(ctx, dir, onProgress)
}
