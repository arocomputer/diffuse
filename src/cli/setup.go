package main

import (
	"bufio"
	"bytes"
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
	"github.com/arocomputer/diffuse/src/providers"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/ui"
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
// otherwise --reviewer says everything. All of its output goes to out.
func setupCommand(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	reviewer := flags.String("reviewer", "", "claude, codex, a provider ("+providerIDs()+") or api (your own Chat Completions URL)")
	model := flags.String("model", "", "model name (optional for a provider with a default)")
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
	term := ui.New(out)
	reader := bufio.NewReader(input)
	ask := func(question string) string {
		term.Prompt(question)
		line, _ := reader.ReadString('\n')
		return strings.TrimSpace(line)
	}
	if *reviewer == "" {
		if !interactive() {
			fmt.Fprintln(stderr, "diffuse setup: run it in a terminal, or pass --reviewer (claude, codex, a provider, or api)")
			return 2
		}
		term.Heading("Diffuse setup")
		var typed string
		var err error
		*reviewer, typed, err = chooseReviewer(terminalPicker(term), ask)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 130
		}
		if *endpoint == "" {
			*endpoint = typed
		}
		term.Blank()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	profile, label := config.Settings{Kind: *reviewer}, ""
	switch *reviewer {
	case "claude", "codex":
		sandbox, err := setupAgent(ctx, term, *reviewer, ask)
		if err != nil {
			term.Blank()
			term.Fail("Setup stopped", err.Error())
			return 1
		}
		profile.Sandbox, profile.Model = sandbox, *model
		label = managed.Label(*reviewer) + ", Diffuse's own copy"
	default:
		var err error
		if profile, label, err = providerProfile(*reviewer, *model, *endpoint, ask); err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 2
		}
	}
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 3
	}
	if err := config.Save(path, profile); err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	if profile.Kind == "api" || profile.Kind == "anthropic" {
		resolved, _ := profile.Resolve()
		switch {
		case !backend.NeedsKey(resolved):
		case os.Getenv(resolved.APIKeyEnv) == "":
			term.Warn(resolved.APIKeyEnv+" is not set", "export your API key before reviewing")
		default:
			term.OK(resolved.APIKeyEnv+" found", "")
		}
	}
	term.Blank()
	term.OK("Ready", label)
	term.Blank()
	term.Say("%s", term.Bold("Next"))
	term.Say("  %s  %s", term.Code("diffuse review --dry-run"), term.Dim("see what a review would send, and to whom"))
	term.Say("  %s            %s", term.Code("diffuse review"), term.Dim("review your changes"))
	term.Blank()
	return 0
}

// providerIDs lists the preset providers, for help text.
func providerIDs() string {
	var ids []string
	for _, p := range providers.All() {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

// providerProfile turns a provider choice into settings: a preset (a name from the
// table), or "api" with the caller's own Chat Completions URL. The model defaults to the
// preset's; a local server or a custom URL has none, so it is asked for.
func providerProfile(reviewer, model, endpoint string, ask func(string) string) (config.Settings, string, error) {
	profile := config.Settings{Kind: "api", Model: model}
	label := ""
	if preset, ok := providers.Find(reviewer); ok {
		label = preset.Name
		profile.Endpoint, profile.APIKeyEnv = preset.Endpoint, preset.KeyEnv
		if preset.Protocol == "messages" {
			profile.Kind, profile.Endpoint = "anthropic", ""
		}
		if profile.Model == "" {
			profile.Model = preset.Model
		}
		if profile.Model == "" && interactive() {
			profile.Model = ask("Model name (the one your server has loaded):")
		}
	} else if reviewer == "api" {
		label = "your endpoint"
		profile.Endpoint = endpoint
		if profile.Endpoint == "" && interactive() {
			profile.Endpoint = ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions):")
		}
		if profile.Model == "" && interactive() {
			profile.Model = ask("Model name:")
		}
	} else {
		return profile, "", fmt.Errorf("unknown reviewer %q; use claude, codex, %s or api", reviewer, providerIDs())
	}
	if profile.Model == "" {
		return profile, "", fmt.Errorf("%s needs a model: pass --model", label)
	}
	if profile.Kind == "api" {
		if _, err := runner.New(runner.Config{Endpoint: profile.Endpoint, Model: profile.Model}); err != nil {
			return profile, "", fmt.Errorf("%s: %v", label, err)
		}
	}
	return profile, label + ", model " + profile.Model, nil
}

// picker shows a titled list and returns the index chosen; the real one is the arrow-key
// ui.Term.Select, tests pass a scripted one.
type picker func(title string, choices []ui.Choice, selected int) (int, error)

// terminalPicker is the picker for a person at a terminal.
func terminalPicker(term *ui.Term) picker {
	return func(title string, choices []ui.Choice, selected int) (int, error) {
		return term.Select(title, choices, selected, os.Stdin)
	}
}

// chooseReviewer shows the list, marking what the machine already has, and returns the
// reviewer key (and, if the person typed their own URL, that endpoint). Claude Code is
// preselected, so Enter alone takes the recommended path.
func chooseReviewer(pick picker, ask func(string) string) (reviewer, endpoint string, err error) {
	local := func(command string) string {
		if path, err := lookPath(command); err == nil && path != "" {
			return "yours is left alone"
		}
		return ""
	}
	key := func(name string) string {
		if os.Getenv(name) != "" {
			return name + " found"
		}
		return ""
	}
	ids := []string{"claude", "codex", "anthropic", "openai", "openrouter", "opencode", "more"}
	i, err := pick("How should Diffuse review your code?", []ui.Choice{
		{Label: "Claude Code", Detail: "its own copy, your Claude account", Note: local("claude")},
		{Label: "Codex", Detail: "its own copy, your ChatGPT account", Note: local("codex")},
		{Label: "Anthropic API", Detail: "needs ANTHROPIC_API_KEY", Note: key("ANTHROPIC_API_KEY")},
		{Label: "OpenAI API", Detail: "needs OPENAI_API_KEY", Note: key("OPENAI_API_KEY")},
		{Label: "OpenRouter", Detail: "needs OPENROUTER_API_KEY, many models", Note: key("OPENROUTER_API_KEY")},
		{Label: "OpenCode", Detail: "needs OPENCODE_API_KEY, OpenCode's model gateway", Note: key("OPENCODE_API_KEY")},
		{Label: "Another provider…", Detail: "Google, xAI, DeepSeek, Mistral, Ollama, LM Studio or your own URL"},
	}, 0)
	if err != nil || ids[i] != "more" {
		return ids[i%len(ids)], "", err
	}
	var rest []providers.Provider
	var choices []ui.Choice
	for _, p := range providers.All() {
		switch p.ID {
		case "anthropic", "openai", "openrouter", "opencode":
			continue
		}
		rest = append(rest, p)
		choices = append(choices, ui.Choice{Label: p.Name, Note: key(p.KeyEnv)})
	}
	choices = append(choices, ui.Choice{Label: "Your own URL…", Detail: "any OpenAI-style Chat Completions endpoint"})
	i, err = pick("Which provider?", choices, 0)
	if err != nil {
		return "", "", err
	}
	if i < len(rest) {
		return rest[i].ID, "", nil
	}
	for {
		url := ask("Chat Completions URL (for example http://127.0.0.1:8000/v1/chat/completions):")
		if strings.HasPrefix(url, "http") {
			return "api", url, nil
		}
		fmt.Fprintln(os.Stderr, "  Please enter a URL that starts with http.")
	}
}

// setupAgent installs the pinned managed copy and signs it in, narrating each step. It
// returns the sandbox setting to record: "" for default isolation, or "none" if the
// person accepted running without one.
func setupAgent(ctx context.Context, term *ui.Term, name string, ask func(string) string) (string, error) {
	label := managed.Label(name)
	if !managed.Supported(name) {
		return "", fmt.Errorf("there is no managed %s build for this platform", label)
	}
	if managed.Current(name) {
		term.OK(label+" "+managed.Version(name), "installed")
	} else {
		bar := term.Progress("Downloading "+label+" "+managed.Version(name), label+" "+managed.Version(name))
		var total int64
		err := managed.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) })
		if err != nil {
			bar.Fail(err.Error())
			return "", err
		}
		bar.Done("downloaded, " + ui.Size(total) + ", checksum verified")
	}
	sandbox := ""
	settings, err := backend.AgentConfig(config.Settings{Kind: name}, 0)
	if err != nil {
		return "", err
	}
	if _, err := agent.New(settings); err != nil {
		if !interactive() || !strings.Contains(err.Error(), "no sandbox available") {
			return "", err
		}
		term.Warn("No sandbox available", "the agent could read any file your user can")
		if !strings.HasPrefix(strings.ToLower(ask("Continue without isolation? [y/N]")), "y") {
			return "", fmt.Errorf("install bubblewrap, then run 'diffuse setup' again")
		}
		sandbox, settings.Sandbox = "none", "none"
	} else {
		term.OK("Sandbox ready", sandboxName())
	}
	if ok, _ := agent.SignedIn(ctx, settings); ok {
		term.OK("Signed in to "+label, "")
		return sandbox, nil
	}
	var extra []string
	switch {
	case name == "codex" && headless():
		extra = []string{"--device-auth"}
		term.Say("No browser here, so sign-in uses a code you enter from another device.")
	case headless():
		term.Say("No browser here: open the link below on any device, then paste the code back.")
	}
	term.Ask("Sign in to "+label, "separate from any "+label+" you use yourself")
	quote := &quoteWriter{term: term}
	err = agent.Login(ctx, settings, extra, input, quote, quote)
	quote.Flush()
	if err != nil {
		return "", fmt.Errorf("sign-in did not finish: %w", err)
	}
	if ok, _ := agent.SignedIn(ctx, settings); !ok {
		return "", fmt.Errorf("sign-in did not finish; run 'diffuse setup' to try again")
	}
	term.OK("Signed in to "+label, "")
	return sandbox, nil
}

func sandboxName() string {
	if runtime.GOOS == "linux" {
		return "bubblewrap"
	}
	return "isolated"
}

// quoteWriter shows a vendor tool's sign-in output calmly: indented and quiet, without
// its own "opening browser" and prompt chatter, but with every link and code intact.
type quoteWriter struct {
	term *ui.Term
	buf  []byte
}

func (q *quoteWriter) Write(p []byte) (int, error) {
	q.buf = append(q.buf, p...)
	for {
		i := bytes.IndexByte(q.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		q.emit(string(q.buf[:i]))
		q.buf = q.buf[i+1:]
	}
}

// Flush emits a final line that had no newline.
func (q *quoteWriter) Flush() {
	q.emit(string(q.buf))
	q.buf = nil
}

func (q *quoteWriter) emit(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "Opening browser") || strings.HasPrefix(trimmed, "Paste code") {
		return
	}
	if i := strings.Index(trimmed, "https://"); i >= 0 {
		q.term.Say("    Open this link to sign in:")
		q.term.Quote(trimmed[i:])
		q.term.Say("    If you are asked for a code, paste it here and press Enter.")
		return
	}
	q.term.Quote(trimmed)
}

// updateCommand brings the managed agents to the versions this Diffuse is pinned to.
// Diffuse itself will update here too once releases are published; until then it is
// updated by installing a newer build.
func updateCommand(args []string, out, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "diffuse update: takes no arguments")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	term := ui.New(out)
	term.Blank()
	failed := false
	for _, name := range managed.Names() {
		label := managed.Label(name)
		switch installed := managed.Installed(name); {
		case installed == "":
			term.Say("%s  %s", label, term.Dim("not installed (run 'diffuse setup' to choose it)"))
		case managed.Current(name):
			term.OK(label+" "+installed, "up to date")
		default:
			bar := term.Progress("Updating "+label+" to "+managed.Version(name), label+" "+managed.Version(name))
			var total int64
			if err := managed.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) }); err != nil {
				bar.Fail(err.Error())
				failed = true
				continue
			}
			bar.Done(ui.Size(total) + ", checksum verified, still signed in")
		}
	}
	term.Say("Diffuse  %s", term.Dim("no release channel yet; update by installing a newer build"))
	term.Blank()
	if failed {
		return 1
	}
	return 0
}

// lookPath is exec.LookPath, replaceable in tests.
var lookPath = exec.LookPath

// firstNonEmpty returns the first argument that is not empty.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
