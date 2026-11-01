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
	"github.com/arocomputer/diffuse/src/config"
	"github.com/arocomputer/diffuse/src/managed"
	"github.com/arocomputer/diffuse/src/reviewer"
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
	choice := flags.String("reviewer", "", "claude, codex, a provider ("+providerIDs()+") or api (your own Chat Completions URL)")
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
	if *choice == "" {
		if !interactive() {
			fmt.Fprintln(stderr, "diffuse setup: run it in a terminal, or pass --reviewer (claude, codex, a provider, or api)")
			return 2
		}
		term.Heading("Diffuse setup")
		var typed string
		var err error
		*choice, typed, err = chooseReviewer(terminalPicker(term), ask)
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
	profile, label := config.Settings{Kind: *choice}, ""
	switch *choice {
	case "claude", "codex":
		sandbox, err := setupAgent(ctx, term, *choice, ask)
		if err != nil {
			term.Blank()
			term.Fail("Setup stopped", err.Error())
			return 1
		}
		profile.Sandbox, profile.Model = sandbox, *model
		label = managed.Label(*choice) + ", Diffuse's own copy"
	default:
		var err error
		if profile, label, err = providerProfile(*choice, *model, *endpoint, ask); err != nil {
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
		case !reviewer.NeedsKey(resolved):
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
	settings, err := reviewer.AgentConfig(config.Settings{Kind: name}, 0)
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
