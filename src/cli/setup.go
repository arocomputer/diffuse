package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/arocomputer/diffuse/src/agent"
	"github.com/arocomputer/diffuse/src/backend"
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/runner"
)

// interactive reports whether a person can answer prompts; tests replace it.
var interactive = func() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// headless reports a machine with no way to open a browser, where a sign-in must be
// completed from another device (a pasted code, or a device code).
func headless() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return true
	}
	return runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// setupCommand chooses how Diffuse reviews and gets it ready: for Claude Code or
// Codex it installs Diffuse's own pinned copy and signs it in; for an API it records
// the provider and model. Questions are asked only when a person is at the terminal;
// otherwise --reviewer says everything.
func setupCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	reviewer := flags.String("reviewer", "", "claude, codex, anthropic, openai or api (an OpenAI-compatible endpoint)")
	model := flags.String("model", "", "model identifier (required for the API reviewers)")
	endpoint := flags.String("endpoint", "", "api: the Chat Completions URL")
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
	reader := bufio.NewReader(input)
	ask := func(prompt string) string {
		fmt.Fprintf(stderr, "%s", prompt)
		line, _ := reader.ReadString('\n')
		return strings.TrimSpace(line)
	}
	if *reviewer == "" {
		if !interactive() {
			fmt.Fprintln(stderr, "diffuse setup: run it in a terminal, or pass --reviewer claude|codex|anthropic|openai|api")
			return 2
		}
		*reviewer = chooseReviewer(ask, stderr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	profile := config.Profile{Kind: *reviewer}
	switch *reviewer {
	case "claude", "codex":
		sandbox, err := setupAgent(ctx, *reviewer, ask, stderr)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 1
		}
		profile.Sandbox, profile.Model = sandbox, *model
	case "anthropic", "openai", "api":
		profile.Model, profile.Endpoint = *model, *endpoint
		if *reviewer == "api" && profile.Endpoint == "" && interactive() {
			profile.Endpoint = ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions): ")
		}
		if profile.Model == "" && interactive() {
			profile.Model = ask("Model identifier: ")
		}
		if _, err := runner.New(runner.Config{Endpoint: firstNonEmpty(profile.Endpoint, "https://example.invalid/x"), Model: profile.Model}); err != nil || profile.Model == "" || (*reviewer == "api" && profile.Endpoint == "") {
			fmt.Fprintln(stderr, "diffuse setup: the API reviewers need --model (and --endpoint for api)")
			return 2
		}
	default:
		fmt.Fprintf(stderr, "diffuse setup: unknown reviewer %q\n", *reviewer)
		return 2
	}
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 3
	}
	file, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 3
	}
	if file.Profiles == nil {
		file.Profiles = map[string]config.Profile{}
	}
	file.Profiles["default"], file.DefaultProfile = profile, "default"
	if err := config.Save(path, file); err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	fmt.Fprintf(stdout, "Ready: reviewing with %s.\n", describe(profile))
	switch profile.Kind {
	case "anthropic", "openai":
		_, resolved, _ := file.Resolve(os.Getenv, "default")
		if os.Getenv(resolved.APIKeyEnv) == "" {
			fmt.Fprintf(stdout, "Export your API key as %s before reviewing.\n", resolved.APIKeyEnv)
		}
	}
	fmt.Fprintln(stdout, "Next: 'diffuse review --dry-run' shows what a review would send; 'diffuse review' runs one.")
	return 0
}

func describe(p config.Profile) string {
	switch p.Kind {
	case "claude", "codex":
		return managed.Label(p.Kind) + " (Diffuse's own contained copy)"
	case "anthropic":
		return "the Anthropic API, model " + p.Model
	case "openai":
		return "the OpenAI API, model " + p.Model
	}
	return p.Endpoint + ", model " + p.Model
}

// chooseReviewer shows the menu, marking what the machine already has.
func chooseReviewer(ask func(string) string, stderr io.Writer) string {
	local := func(command string) string {
		if path, err := lookPath(command); err == nil && path != "" {
			return "  (you have one installed; Diffuse uses its own copy and never touches yours)"
		}
		return ""
	}
	key := func(name string) string {
		if os.Getenv(name) != "" {
			return "  (" + name + " is set)"
		}
		return ""
	}
	fmt.Fprintln(stderr, "How should Diffuse review your code?")
	fmt.Fprintln(stderr, "  1) Claude Code   contained copy, sign in with your Claude account"+local("claude"))
	fmt.Fprintln(stderr, "  2) Codex         contained copy, sign in with your ChatGPT account"+local("codex"))
	fmt.Fprintln(stderr, "  3) Anthropic API uses ANTHROPIC_API_KEY"+key("ANTHROPIC_API_KEY"))
	fmt.Fprintln(stderr, "  4) OpenAI API    uses OPENAI_API_KEY"+key("OPENAI_API_KEY"))
	fmt.Fprintln(stderr, "  5) Another OpenAI-compatible endpoint, such as a local model")
	choice := map[string]string{"": "claude", "1": "claude", "2": "codex", "3": "anthropic", "4": "openai", "5": "api"}
	for {
		if picked, ok := choice[ask("Choose [1]: ")]; ok {
			return picked
		}
		fmt.Fprintln(stderr, "Please enter 1-5.")
	}
}

// setupAgent installs the pinned managed copy and signs it in. It returns the sandbox
// setting to record: "" for the default isolation, or "none" if the person accepted
// running without one.
func setupAgent(ctx context.Context, name string, ask func(string) string, stderr io.Writer) (string, error) {
	if !managed.Supported(name) {
		return "", fmt.Errorf("there is no managed %s build for this platform", managed.Label(name))
	}
	if !managed.Current(name) {
		if err := managed.Install(ctx, name, stderr); err != nil {
			return "", err
		}
	}
	sandbox := ""
	probe := config.Profile{Kind: name}
	settings, err := backend.AgentConfig("default", probe, 0)
	if err != nil {
		return "", err
	}
	if _, err := agent.New(settings); err != nil {
		if !interactive() || !strings.Contains(err.Error(), "no sandbox available") {
			return "", err
		}
		fmt.Fprintln(stderr, "No sandbox (bubblewrap) is available, so the agent could read any file your user can.")
		if !strings.HasPrefix(strings.ToLower(ask("Continue without isolation? [y/N]: ")), "y") {
			return "", fmt.Errorf("install bubblewrap and run 'diffuse setup' again")
		}
		sandbox = "none"
		settings.Sandbox = "none"
	}
	if ok, _ := agent.SignedIn(ctx, settings); ok {
		fmt.Fprintf(stderr, "%s is already signed in.\n", managed.Label(name))
		return sandbox, nil
	}
	var extra []string
	if name == "codex" && headless() {
		extra = []string{"--device-auth"}
		fmt.Fprintln(stderr, "This looks like a machine without a browser; using a device code you can enter from another device.")
	} else if headless() {
		fmt.Fprintln(stderr, "This looks like a machine without a browser: open the printed link on another device and paste the code back here.")
	}
	fmt.Fprintf(stderr, "Signing in to %s (this is separate from any %s you use yourself)...\n", managed.Label(name), managed.Label(name))
	if err := agent.Login(ctx, settings, extra, input, os.Stderr, os.Stderr); err != nil {
		return "", fmt.Errorf("sign-in did not complete: %w", err)
	}
	if ok, _ := agent.SignedIn(ctx, settings); !ok {
		return "", fmt.Errorf("sign-in did not complete; run 'diffuse setup' to try again")
	}
	return sandbox, nil
}

// updateCommand brings the managed agents to the versions this Diffuse is pinned to.
// Diffuse itself will update here too once releases are published; until then it is
// updated by installing a newer build.
func updateCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "diffuse update: takes no arguments")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := false
	for _, name := range managed.Names() {
		switch installed := managed.Installed(name); {
		case installed == "":
			fmt.Fprintf(stdout, "%s: not installed (run 'diffuse setup' to choose it)\n", managed.Label(name))
		case managed.Current(name):
			fmt.Fprintf(stdout, "%s: up to date (%s)\n", managed.Label(name), installed)
		default:
			fmt.Fprintf(stdout, "%s: updating %s to %s\n", managed.Label(name), installed, managed.Version(name))
			if err := managed.Install(ctx, name, stdout); err != nil {
				fmt.Fprintf(stderr, "diffuse update: %s: %v\n", managed.Label(name), err)
				failed = true
			}
		}
	}
	fmt.Fprintln(stdout, "Diffuse: no release channel yet; update by installing a newer build.")
	if failed {
		return 1
	}
	return 0
}

// lookPath is exec.LookPath, replaceable in tests.
var lookPath = exec.LookPath
