package manage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
	terminal "golang.org/x/term"
)

func account(command string, args []string, out, stderr io.Writer) int {
	usage := "Usage: diffuse " + command + " [provider]\n\n"
	if command == "login" {
		if len(args) == 1 {
			switch args[0] {
			case "--migrate":
				if err := config.MigrateKeys(); err != nil {
					fmt.Fprintln(stderr, "diffuse login:", err)
					return 1
				}
				fmt.Fprintln(out, "Provider keys are up to date.")
				return 0
			case "--list":
				ids, err := config.SavedProviders()
				if err != nil {
					fmt.Fprintln(stderr, "diffuse login:", err)
					return 1
				}
				if len(ids) == 0 {
					fmt.Fprintln(out, "No saved providers.")
				}
				for _, id := range ids {
					fmt.Fprintln(out, id)
				}
				return 0
			}
		}
		usage += `Sign in and set the default provider.

  chatgpt    Browser sign-in, including over SSH
  claude     Your own Claude Code program and its sign-in
  API key    ` + strings.Join(loginChoices()[2:], ", ") + `

Use opencode to choose Zen or Go, or skip the menu with opencode-zen or opencode-go.

  --offline  Save an API key without verifying it
  --list     Show saved providers
  --migrate  Import older API key files into auth.json
`
	} else {
		usage += "Sign out of the named provider or the current one. The configured model stays selected.\n"
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(out, usage)
		return 0
	}
	offline := false
	if command == "login" {
		if i := slices.Index(args, "--offline"); i >= 0 {
			offline = true
			args = slices.Delete(slices.Clone(args), i, i+1)
		}
	}
	if len(args) > 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var id string
	if len(args) == 1 {
		id = args[0]
		if id != "opencode-zen" && !slices.Contains(config.LoginProviders(), id) {
			fmt.Fprint(stderr, usage)
			return 2
		}
	}
	if command == "logout" {
		if id == "opencode-zen" {
			id = "opencode"
		}
		return logout(id, out, stderr)
	}
	if !term.Interactive() {
		fmt.Fprintln(stderr, "diffuse login: use an interactive terminal. For API keys in CI, configure the provider and set its key variable.")
		return 2
	}
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse login:", err)
		return 2
	}
	current, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse login:", err)
		return 2
	}
	t := term.New(stderr)
	t.Header("Login")
	id, err = chooseLogin(terminalPicker(t), current.Provider, id)
	if err != nil {
		return 130
	}
	return login(path, current, id, out, stderr, offline)
}

func loginChoices() []string {
	return slices.DeleteFunc(config.LoginProviders(), func(id string) bool { return id == "opencode-go" })
}

func chooseLogin(pick picker, current, id string) (string, error) {
	if id == "" {
		var choices []term.Choice
		selected := 0
		for i, name := range loginChoices() {
			p, _ := config.Find(name)
			if name == current || name == "opencode" && current == "opencode-go" {
				selected = i
			}
			choices = append(choices, term.Choice{Label: name, Detail: p.Name})
		}
		i, err := pick("Provider", choices, selected)
		if err != nil {
			return "", err
		}
		id = choices[i].Label
	}
	if id == "opencode-zen" {
		return "opencode", nil
	}
	if id != "opencode" {
		return id, nil
	}
	return chooseOpenCodePlan(pick, current)
}

func chooseOpenCodePlan(pick picker, current string) (string, error) {
	selected := 0
	if current == "opencode-go" {
		selected = 1
	}
	i, err := pick("Which OpenCode plan?", []term.Choice{
		{Label: "Zen", Detail: "Pay as you go"},
		{Label: "Go", Detail: "Subscription"},
	}, selected)
	if err != nil {
		return "", err
	}
	if i == 1 {
		return "opencode-go", nil
	}
	return "opencode", nil
}

func login(path string, current config.Settings, id string, out, stderr io.Writer, offline bool) int {
	var err error
	next := config.Settings{Provider: id, Schema: current.Schema, Repositories: current.Repositories, CodeMode: current.CodeMode, Timeout: current.Timeout, Models: current.Models, ReviewModels: current.ReviewModels}
	if current.Provider == id {
		next = current
	}
	if id == config.ChatGPT {
		if offline {
			fmt.Fprintln(stderr, "diffuse login: ChatGPT requires online sign-in")
			return 2
		}
		next.Model, err = signInChatGPT(stderr, next.Model)
		if err != nil {
			fmt.Fprintln(stderr, "diffuse login:", err)
			return 1
		}
	}
	resolved, err := next.Resolve()
	if err == nil {
		_, err = harness.FromSettings(resolved, "")
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse login:", err)
		return 2
	}
	if id == config.Claude {
		if err := connectClaude(stderr, offline); err != nil {
			fmt.Fprintln(stderr, "diffuse login:", err)
			return 1
		}
	} else if id != config.ChatGPT {
		if err := enterKey(resolved, stderr, offline); err != nil {
			fmt.Fprintln(stderr, "diffuse login:", err)
			return 1
		}
	}
	if next.Provider != current.Provider || next.Model != current.Model {
		next.Model = resolved.Model
		if err := config.Save(path, next); err != nil {
			fmt.Fprintln(stderr, "diffuse login: saved credential but could not select provider:", err)
			return 1
		}
	}
	t := term.New(out)
	t.OK("Connected", reviewerLabel(t, resolved))
	if offline && id != "opencode" && id != config.Claude {
		fmt.Fprintln(out, "Run 'diffuse doctor --online' to verify provider access.")
	}
	return 0
}

func logout(id string, out, stderr io.Writer) int {
	var s config.Settings
	var err error
	if id == "" {
		s, err = config.Current()
		id = s.Provider
	} else if id != config.ChatGPT {
		s, err = (config.Settings{Provider: id}).Resolve()
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse logout:", err)
		return 2
	}
	if id == config.ChatGPT {
		stop := term.New(stderr).Working("Signing out")
		revoked, err := harness.LogoutChatGPT()
		stop()
		if err != nil {
			fmt.Fprintln(stderr, "diffuse logout:", err)
			return 1
		}
		term.New(out).OK("Signed out", "ChatGPT · local session cleared")
		if !revoked {
			fmt.Fprintln(stderr, "Could not confirm revocation. Check connected apps in ChatGPT.")
		}
		return 0
	}
	if id == config.Claude {
		fmt.Fprintln(stderr, "diffuse logout: Claude Code keeps this sign-in. Run 'claude auth logout' to end it everywhere.")
		return 2
	}
	if path, err := s.KeyPath(); err != nil {
		fmt.Fprintln(stderr, "diffuse logout:", err)
		return 1
	} else if path == "" {
		fmt.Fprintf(stderr, "diffuse logout: this configuration uses %s. Unset it to remove access.\n", s.APIKeyEnv)
		return 2
	}
	if err := s.ForgetKey(); err != nil {
		fmt.Fprintln(stderr, "diffuse logout:", err)
		return 1
	}
	fmt.Fprintln(out, "No saved key for "+id+". Provider access has not been revoked.")
	if os.Getenv(s.APIKeyEnv) != "" {
		fmt.Fprintln(out, s.APIKeyEnv+" is still set.")
	}
	return 0
}

// connectClaude checks the operator's own sign-in and, unless offline, hands the
// terminal to Claude Code when there is none. Diffuse never reads the sign-in.
func connectClaude(stderr io.Writer, offline bool) error {
	t := term.New(stderr)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	check := func() (string, error) {
		stop := t.Working("Checking Claude Code")
		defer stop()
		return harness.CheckAgent(ctx)
	}
	status, err := check()
	if errors.Is(err, harness.ErrSignedOut) && !offline {
		t.Say("%s  %s", t.Bold("Claude Code"), t.Dim("Starting its own sign-in"))
		if err := harness.SignInAgent(ctx, os.Stdin, stderr); err != nil {
			return err
		}
		status, err = check()
	}
	if err == nil {
		t.OK(status, "")
	}
	return err
}

func signInChatGPT(stderr io.Writer, preferred string) (string, error) {
	file, ok := stderr.(*os.File)
	if !ok || !terminal.IsTerminal(int(file.Fd())) || !term.Interactive() {
		return "", fmt.Errorf("open an interactive terminal to see the private sign-in link")
	}
	t := term.New(stderr)
	t.Say("%s  %s", t.Bold("ChatGPT"), t.Dim("Uses plan quota"))
	t.Say("%s", t.Dim("Session saved here · unencrypted · 0600"))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return harness.LoginChatGPT(ctx, func(ctx context.Context, link string) (string, error) {
		if link != "" {
			t.Blank()
			t.Say("%s", t.Bold("Open this private link"))
			fmt.Fprintln(stderr, link)
			t.Blank()
			t.Say("Waiting for approval  %s", t.Dim("Ctrl-C cancel"))
			t.Say("%s", t.Dim("Over SSH, paste the 127.0.0.1 URL below."))
		} else {
			t.Warn("URL mismatch", "Use this sign-in’s full 127.0.0.1 URL.")
		}
		return term.CallbackURL(ctx, os.Stdin, stderr)
	}, preferred)
}
