package manage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/arocomputer/ai/go/credentials"
	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

func enterKey(s config.Settings, stderr io.Writer, offline bool) error {
	path, err := s.LoginPath()
	if err != nil {
		return err
	}
	override := os.Getenv(s.APIKeyEnv) != ""
	fmt.Fprintf(stderr, "Save or replace the %s key in %s (unencrypted, mode 0600).\n", s.Provider, term.Text(path))
	if override {
		fmt.Fprintln(stderr, s.APIKeyEnv+" takes precedence. Unset it to use the saved key.")
	}
	fmt.Fprintln(stderr, "Get a key at", keyPages[s.Provider])
	prompt := "API key (hidden): "
	if s.Provider == "opencode" {
		fmt.Fprintln(stderr, "OpenCode Zen has no key verification endpoint.")
		prompt = "Save unverified Zen API key (hidden): "
		offline = true
	} else if offline {
		fmt.Fprintln(stderr, "Offline login. The key will be saved without verification.")
	}
	return verifyAndSave(s, stderr, offline, func() (string, error) { return term.Password(os.Stdin, stderr, prompt) }, credentials.Verify)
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

func verifyAndSave(s config.Settings, out io.Writer, offline bool, prompt func() (string, error), verify func(context.Context, string, string) error) error {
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
