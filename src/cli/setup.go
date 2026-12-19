package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"time"

	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/cli/watch"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store/config"
)

func setup(args []string, out, stderr io.Writer) int {
	t := term.New(out)
	if len(args) > 1 || !t.Interactive() || !term.Interactive() {
		return manage.Run(args, out, stderr)
	}
	choose := func(title string, choices ...term.Choice) (int, error) { return t.Select(title, choices, 0, os.Stdin) }
	current, err := config.Current()
	configure := err != nil
	if !configure {
		t.Header("setup")
		i, err := choose("Reviewer", term.Choice{Label: "Keep current", Detail: term.Text(current.Provider + " · " + current.Model)}, term.Choice{Label: "Change provider"})
		if err != nil {
			return 130
		}
		configure = i == 1
	}
	if configure {
		if code := manage.Run(args, out, stderr); code != 0 {
			return code
		}
		current, err = config.Current()
		if err != nil {
			fmt.Fprintln(stderr, "diffuse setup:", err)
			return 2
		}
	}
	if current.NeedsKey() {
		key, _, err := current.Credential()
		if err != nil || key == "" {
			if !slices.Contains(config.LoginProviders(), current.Provider) {
				return 0
			}
			i, err := choose("Provider access", term.Choice{Label: "Sign in"}, term.Choice{Label: "Later"})
			if err != nil {
				return 130
			}
			if i != 0 {
				return 0
			}
			id := current.Provider
			if id == "opencode" {
				id = "opencode-zen"
			}
			if code := manage.Run([]string{"login", id}, out, stderr); code != 0 {
				return code
			}
		}
	}
	i, err := choose("Reviews", term.Choice{Label: "Local", Detail: "Review changes on demand"}, term.Choice{Label: "Automatic", Detail: "Connect a GitHub repository"})
	if err != nil {
		return 130
	}
	if i == 0 {
		return 0
	}
	return setupGitHub(t, out, stderr)
}

func setupGitHub(t *term.Term, out, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if runner.CheckGitHub(ctx) != nil {
		login := exec.CommandContext(ctx, "gh", "auth", "login", "--hostname", "github.com", "--web")
		login.Dir = "/"
		login.Stdin, login.Stdout, login.Stderr = os.Stdin, out, stderr
		if err := login.Run(); err != nil {
			fmt.Fprintln(stderr, "diffuse setup: sign in with the GitHub CLI first")
			return 2
		}
	}
	names, err := runner.Choices(ctx)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse setup:", err)
		return 2
	}
	var choices []term.Choice
	for _, name := range names {
		choices = append(choices, term.Choice{Label: name})
	}
	choices = append(choices, term.Choice{Label: "Enter owner/repository…"})
	selected, err := t.Search("Repository", choices, 0, nil, os.Stdin)
	if err != nil {
		return 130
	}
	connect := []string{"connect", "github"}
	if selected < len(names) {
		connect = append(connect, names[selected])
	}
	if code := watch.Run(connect, out, stderr); code != 0 {
		return code
	}
	t.Say("  %s", t.Dim("Includes existing open PRs. Reviews use your provider and publish to GitHub."))
	if code := watch.Run([]string{"status"}, out, stderr); code != 0 {
		return code
	}
	i, err := t.Select("Automatic reviews", []term.Choice{{Label: "Start later"}, {Label: "Start now", Detail: "Enable background reviews for all connected repositories"}}, 0, os.Stdin)
	if err != nil {
		return 130
	}
	if i == 0 {
		t.Say("  %s", t.Code("diffuse start"))
		return 0
	}
	return watch.Run([]string{"start"}, out, stderr)
}
