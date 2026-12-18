package manage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/arocomputer/ai/go/credentials"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

const authUsage = `Usage: diffuse auth <command> [provider] [--offline]

  login     Save or replace a provider key using a hidden prompt
  list      List providers with saved keys
  check     Check access without making a model call
  logout    Delete one provider's saved key on this machine
  migrate   Move older provider key files into auth.json

Login, check and logout default to the configured provider.
Use --offline with login or check to skip verification.`

func auth(args []string, out, stderr io.Writer) int {
	if len(args) == 1 {
		switch args[0] {
		case "--help", "-h":
			fmt.Fprintln(out, authUsage)
			return 0
		case "migrate":
			if err := config.MigrateKeys(); err != nil {
				fmt.Fprintln(stderr, "diffuse auth migrate:", err)
				return 1
			}
			fmt.Fprintln(out, "Provider keys are up to date.")
			return 0
		case "list":
			ids, err := config.SavedProviders()
			if err != nil {
				fmt.Fprintln(stderr, "diffuse auth list:", err)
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
	offline := false
	if len(args) > 1 && (args[0] == "login" || args[0] == "check") {
		if i := slices.Index(args, "--offline"); i >= 0 {
			offline = true
			args = slices.Delete(slices.Clone(args), i, i+1)
		}
	}
	if len(args) < 1 || len(args) > 2 || (args[0] != "login" && args[0] != "logout" && args[0] != "check") {
		fmt.Fprintln(stderr, authUsage)
		return 2
	}
	var s config.Settings
	var err error
	if len(args) == 2 {
		p, ok := config.Find(args[1])
		if !ok || p.Local {
			fmt.Fprintln(stderr, "diffuse auth: choose a built-in hosted provider")
			return 2
		}
		s, err = (config.Settings{Provider: p.ID}).Resolve()
	} else {
		s, err = config.Current()
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse auth:", err)
		return 2
	}
	if args[0] == "check" {
		key, source, err := s.Credential()
		if err == nil && key == "" && s.NeedsKey() {
			err = errors.New(source)
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse auth check:", err)
			return 1
		}
		if offline || !s.NeedsKey() || s.Provider == config.Custom {
			fmt.Fprintf(out, "%s · %s (local check only, unverified)\n", s.Provider, source)
			return 0
		}
		fmt.Fprintf(out, "Checking %s · %s\n", s.Provider, source)
		if err := credentials.Verify(context.Background(), s.Provider, key); err != nil {
			fmt.Fprintln(stderr, "diffuse auth check:", err)
			return 1
		}
		fmt.Fprintln(out, "Provider access confirmed. Model access was not tested.")
		return 0
	}
	override := os.Getenv(s.APIKeyEnv) != ""
	if args[0] == "logout" {
		if err := s.ForgetKey(); err != nil {
			fmt.Fprintln(stderr, "diffuse auth logout:", err)
			return 1
		}
		fmt.Fprintln(out, "No saved key for "+s.Provider+". Provider access has not been revoked.")
		if override {
			fmt.Fprintln(out, s.APIKeyEnv+" is still set.")
		}
		return 0
	}
	path, err := s.LoginPath()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse auth login:", err)
		return 2
	}
	if !term.Interactive() {
		fmt.Fprintln(stderr, "diffuse auth login: enter the key at a terminal or set "+s.APIKeyEnv)
		return 2
	}
	fmt.Fprintf(stderr, "Save or replace the %s key in %s (unencrypted, mode 0600).\n", s.Provider, term.Text(path))
	if override {
		fmt.Fprintln(stderr, s.APIKeyEnv+" takes precedence. Unset it to use the saved key.")
	}
	fmt.Fprintln(stderr, "Get a key at", keyPages[s.Provider])
	if offline {
		fmt.Fprintln(stderr, "Offline login. The key will be saved without verification.")
	} else if s.Provider == "opencode" {
		fmt.Fprintln(stderr, "Diffuse cannot verify pay-as-you-go OpenCode keys. To store an unverified key, use 'diffuse auth login opencode --offline'.")
		return 2
	}
	err = login(s, stderr, offline, func() (string, error) { return term.Password(os.Stdin, stderr, "API key (hidden): ") }, credentials.Verify)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse auth login:", err)
		return 1
	}
	fmt.Fprintln(out, "Saved a local key for "+s.Provider+".")
	return 0
}

var keyPages = map[string]string{
	"anthropic":   "https://platform.claude.com/settings/keys",
	"openai":      "https://platform.openai.com/api-keys",
	"openrouter":  "https://openrouter.ai/settings/keys",
	"opencode":    "https://opencode.ai/zen",
	"opencode-go": "https://opencode.ai/go",
	"google":      "https://aistudio.google.com/apikey",
	"deepseek":    "https://platform.deepseek.com/api_keys",
	"xai":         "https://console.x.ai/",
	"mistral":     "https://console.mistral.ai/api-keys/",
}

func login(s config.Settings, out io.Writer, offline bool, prompt func() (string, error), verify func(context.Context, string, string) error) error {
	for range 3 {
		key, err := prompt()
		if err != nil || key == "" {
			return errors.New("key entry cancelled. No key saved")
		}
		if !config.ValidKey(key) {
			fmt.Fprintln(out, "Expected one API key without spaces or control characters.")
			continue
		}
		if !offline {
			fmt.Fprintln(out, "Checking provider access without running a model…")
			err = verify(context.Background(), s.Provider, key)
			if errors.Is(err, credentials.ErrRejected) {
				fmt.Fprintln(out, err)
				continue
			}
			if err != nil {
				return fmt.Errorf("%w. No key saved. Use --offline only to store an unverified key", err)
			}
			fmt.Fprintln(out, "Provider access confirmed. Model access was not tested.")
		}
		return s.SaveKey(key)
	}
	return errors.New("three unsuccessful attempts. No key saved")
}
