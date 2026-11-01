// Package manage is the commands that look after the installation rather than review
// code: setup (with its lists in menu.go), doctor, update (with the release logic),
// uninstall and paths. Run dispatches them by name.
package manage

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/agents/diffuse"
	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

// Run handles one management command: args[0] names it (setup, doctor, update,
// uninstall or paths) and the rest are its arguments. It never exits the process.
func Run(args []string, stdout, stderr io.Writer) int {
	rest := args[1:]
	switch args[0] {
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

// headless reports a machine with no way to open a browser, where a sign-in must be
// completed from another device (a pasted code, or a device code).
func headless() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return true
	}
	return runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// setup chooses the reviewer and gets it ready: for diffuse it records the
// provider and model; for claude or codex it installs Diffuse's own pinned copy and signs
// it in. Questions are asked only when a person is at the terminal; otherwise the flags
// must say everything. All of its output goes to out.
func setup(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	choice := flags.String("reviewer", "", "diffuse (built-in, with a provider), claude or codex")
	provider := flags.String("provider", "", "with --reviewer diffuse: "+providerIDs()+" or custom (your own Chat Completions URL)")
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
	// The diffuse reviewer checks its model more strictly once a provider is known; this
	// check stops a bad agent model before anything is downloaded, signed in or saved.
	if err := share.CheckModel(*model); err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	t := term.New(out)
	reader := bufio.NewReader(term.Input)
	ask := func(question string) string {
		t.Prompt(question)
		line, _ := reader.ReadString('\n')
		return strings.TrimSpace(line)
	}
	var profile config.Settings
	switch *choice {
	case "":
		if *provider != "" || *endpoint != "" {
			fmt.Fprintln(stderr, "diffuse setup: --provider and --endpoint go with --reviewer diffuse")
			return 2
		}
		if !term.Interactive() {
			fmt.Fprintln(stderr, "diffuse setup: run it in a terminal, or pass --reviewer (diffuse, claude or codex)")
			return 2
		}
		t.Heading("diffuse setup")
		var err error
		if profile, err = chooseReviewer(terminalPicker(t), ask, *model); err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 130
		}
		t.Blank()
	case "diffuse":
		if *provider == "" {
			fmt.Fprintln(stderr, "diffuse setup: --reviewer diffuse needs --provider ("+providerIDs()+" or custom)")
			return 2
		}
		profile = config.Settings{Kind: "diffuse", Provider: *provider, Model: *model, Endpoint: *endpoint}
	case "claude", "codex":
		if *provider != "" || *endpoint != "" {
			fmt.Fprintln(stderr, "diffuse setup: --provider and --endpoint go with --reviewer diffuse")
			return 2
		}
		profile = config.Settings{Kind: *choice, Model: *model}
	default:
		if _, ok := config.Find(*choice); ok || *choice == config.Custom {
			fmt.Fprintf(stderr, "diffuse setup: use --reviewer diffuse --provider %s\n", *choice)
		} else if *choice == "api" {
			fmt.Fprintln(stderr, "diffuse setup: use --reviewer diffuse --provider custom")
		} else {
			fmt.Fprintf(stderr, "diffuse setup: unknown reviewer %q; use diffuse, claude or codex\n", *choice)
		}
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	label := ""
	switch profile.Kind {
	case "claude", "codex":
		sandbox, err := setupAgent(ctx, t, profile.Kind, ask)
		if err != nil {
			t.Blank()
			t.Fail("Setup stopped", err.Error())
			return 1
		}
		profile.Sandbox = sandbox
		label = profile.Kind + " · " + agents.Label(profile.Kind)
	default:
		var err error
		if profile, err = diffuseSettings(profile.Provider, profile.Model, profile.Endpoint); err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 2
		}
		label = ReviewerName(profile)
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
	if profile.Kind == "diffuse" {
		resolved, _ := profile.Resolve()
		switch {
		case !agents.NeedsKey(resolved):
		case os.Getenv(resolved.APIKeyEnv) == "":
			t.Warn(resolved.APIKeyEnv+" is not set", "export your API key before reviewing")
		default:
			t.OK(resolved.APIKeyEnv+" found", "")
		}
	}
	t.Blank()
	t.OK("Ready", label)
	t.Blank()
	t.Say("%s", t.Bold("Next"))
	t.Say("  %s  %s", t.Code("diffuse review --dry-run"), t.Dim("see what a review would send, and to whom"))
	t.Say("  %s            %s", t.Code("diffuse review"), t.Dim("review your changes"))
	t.Blank()
	return 0
}

// setupAgent installs the pinned managed copy and signs it in, narrating each step. It
// returns the sandbox setting to record: "" for default isolation, or "none" if the
// person accepted running without one.
func setupAgent(ctx context.Context, t *term.Term, name string, ask func(string) string) (string, error) {
	label := agents.Label(name)
	if !agents.Supported(name) {
		return "", fmt.Errorf("there is no managed %s build for this platform", label)
	}
	if agents.Current(name) {
		t.OK(label+" "+agents.Version(name), "installed")
	} else {
		bar := t.Progress("Downloading "+label+" "+agents.Version(name), label+" "+agents.Version(name))
		var total int64
		err := agents.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) })
		if err != nil {
			bar.Fail(err.Error())
			return "", err
		}
		bar.Done("downloaded, " + term.Megabytes(total) + ", checksum verified")
	}
	sandbox := ""
	settings, err := agents.ConfigFor(config.Settings{Kind: name}, 0)
	if err != nil {
		return "", err
	}
	if _, err := share.NewRunner(settings); err != nil {
		if !term.Interactive() || !strings.Contains(err.Error(), "no sandbox available") {
			return "", err
		}
		t.Warn("No sandbox available", "the agent could read any file your user can")
		if !strings.HasPrefix(strings.ToLower(ask("Continue without isolation? [y/N]")), "y") {
			return "", fmt.Errorf("install bubblewrap, then run 'diffuse setup' again")
		}
		sandbox, settings.Sandbox = "none", "none"
	} else {
		t.OK("Sandbox ready", sandboxName())
	}
	if ok, _ := share.SignedIn(ctx, settings); ok {
		t.OK("Signed in to "+label, "")
		return sandbox, nil
	}
	var extra []string
	switch {
	case name == "codex" && headless():
		extra = []string{"--device-auth"}
		t.Say("No browser here, so sign-in uses a code you enter from another device.")
	case headless():
		t.Say("No browser here: open the link below on any device, then paste the code back.")
	}
	t.Ask("Sign in to "+label, "separate from any "+label+" you use yourself")
	quote := &quoteWriter{out: t}
	err = share.Login(ctx, settings, extra, term.Input, quote, quote)
	quote.Flush()
	if err != nil {
		return "", fmt.Errorf("sign-in did not finish: %w", err)
	}
	if ok, _ := share.SignedIn(ctx, settings); !ok {
		return "", fmt.Errorf("sign-in did not finish; run 'diffuse setup' to try again")
	}
	t.OK("Signed in to "+label, "")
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
	out *term.Term
	buf []byte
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
		q.out.Say("    Open this link to sign in:")
		q.out.Quote(trimmed[i:])
		q.out.Say("    If you are asked for a code, paste it here and press Enter.")
		return
	}
	q.out.Quote(trimmed)
}

// providerIDs lists the preset providers, for help text.
func providerIDs() string {
	var ids []string
	for _, p := range config.All() {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

// diffuseSettings checks the diffuse reviewer's settings the way a review will (a known
// provider, an endpoint only for custom, a model when the provider has no default, a
// usable URL) and returns them with the model filled in.
func diffuseSettings(provider, model, endpoint string) (config.Settings, error) {
	settings := config.Settings{Kind: "diffuse", Provider: provider, Model: model, Endpoint: endpoint}
	resolved, err := settings.Resolve()
	if err != nil {
		return settings, err
	}
	if _, err := diffuse.New(diffuse.Config{Protocol: resolved.Protocol, Endpoint: resolved.Endpoint, Model: resolved.Model}); err != nil {
		return settings, err
	}
	settings.Model = resolved.Model
	return settings, nil
}

// ReviewerName describes resolved settings in a line: `diffuse · openrouter · model M`
// (a custom provider shows its URL), or the agent's kind and, when one was chosen, its
// model.
func ReviewerName(s config.Settings) string {
	if s.Kind != "diffuse" {
		if s.Model != "" {
			return s.Kind + " · model " + term.Text(s.Model)
		}
		return s.Kind
	}
	provider := s.Provider
	if provider == config.Custom {
		provider += " · " + term.Text(s.Endpoint)
	}
	return "diffuse · " + provider + " · model " + term.Text(s.Model)
}
