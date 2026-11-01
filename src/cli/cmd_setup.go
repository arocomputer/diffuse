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

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/store"
	"golang.org/x/term"
)

// interactive reports whether a person can answer prompts: stdin is a terminal, not a
// pipe, a file or /dev/null (a character device too, but nobody is behind it). Tests
// replace it.
var interactive = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// headless reports a machine with no way to open a browser, where a sign-in must be
// completed from another device (a pasted code, or a device code).
func headless() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return true
	}
	return runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// setupCommand chooses the reviewer and gets it ready: for diffuse it records the
// provider and model; for claude or codex it installs Diffuse's own pinned copy and signs
// it in. Questions are asked only when a person is at the terminal; otherwise the flags
// must say everything. All of its output goes to out.
func setupCommand(args []string, out, stderr io.Writer) int {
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
	if err := agents.CheckModel(*model); err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	term := New(out)
	reader := bufio.NewReader(input)
	ask := func(question string) string {
		term.Prompt(question)
		line, _ := reader.ReadString('\n')
		return strings.TrimSpace(line)
	}
	var profile store.Settings
	switch *choice {
	case "":
		if *provider != "" || *endpoint != "" {
			fmt.Fprintln(stderr, "diffuse setup: --provider and --endpoint go with --reviewer diffuse")
			return 2
		}
		if !interactive() {
			fmt.Fprintln(stderr, "diffuse setup: run it in a terminal, or pass --reviewer (diffuse, claude or codex)")
			return 2
		}
		term.Heading("diffuse setup")
		var err error
		if profile, err = chooseReviewer(terminalPicker(term), ask, *model); err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 130
		}
		term.Blank()
	case "diffuse":
		if *provider == "" {
			fmt.Fprintln(stderr, "diffuse setup: --reviewer diffuse needs --provider ("+providerIDs()+" or custom)")
			return 2
		}
		profile = store.Settings{Kind: "diffuse", Provider: *provider, Model: *model, Endpoint: *endpoint}
	case "claude", "codex":
		if *provider != "" || *endpoint != "" {
			fmt.Fprintln(stderr, "diffuse setup: --provider and --endpoint go with --reviewer diffuse")
			return 2
		}
		profile = store.Settings{Kind: *choice, Model: *model}
	default:
		if _, ok := store.Find(*choice); ok || *choice == store.Custom {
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
		sandbox, err := setupAgent(ctx, term, profile.Kind, ask)
		if err != nil {
			term.Blank()
			term.Fail("Setup stopped", err.Error())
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
		label = reviewerName(profile)
	}
	path, err := store.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 3
	}
	if err := store.Save(path, profile); err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	if profile.Kind == "diffuse" {
		resolved, _ := profile.Resolve()
		switch {
		case !agents.NeedsKey(resolved):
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

// setupAgent installs the pinned managed copy and signs it in, narrating each step. It
// returns the sandbox setting to record: "" for default isolation, or "none" if the
// person accepted running without one.
func setupAgent(ctx context.Context, term *Term, name string, ask func(string) string) (string, error) {
	label := agents.Label(name)
	if !agents.Supported(name) {
		return "", fmt.Errorf("there is no managed %s build for this platform", label)
	}
	if agents.Current(name) {
		term.OK(label+" "+agents.Version(name), "installed")
	} else {
		bar := term.Progress("Downloading "+label+" "+agents.Version(name), label+" "+agents.Version(name))
		var total int64
		err := agents.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) })
		if err != nil {
			bar.Fail(err.Error())
			return "", err
		}
		bar.Done("downloaded, " + megabytes(total) + ", checksum verified")
	}
	sandbox := ""
	settings, err := agents.VendorConfigFor(store.Settings{Kind: name}, 0)
	if err != nil {
		return "", err
	}
	if _, err := agents.NewVendor(settings); err != nil {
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
	if ok, _ := agents.SignedIn(ctx, settings); ok {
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
	err = agents.Login(ctx, settings, extra, input, quote, quote)
	quote.Flush()
	if err != nil {
		return "", fmt.Errorf("sign-in did not finish: %w", err)
	}
	if ok, _ := agents.SignedIn(ctx, settings); !ok {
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
	term *Term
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

// input is where prompts read answers; tests replace it.
var input io.Reader = os.Stdin
