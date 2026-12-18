package manage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/config"
)

const authUsage = `Usage: diffuse auth <command>

  login    Save or replace the configured provider's key using a hidden prompt
  check    Verify OpenCode Go access and plan limits without a model request
  logout   Delete the configured provider's saved key on this machine`

func auth(args []string, out, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, authUsage)
		return 0
	}
	if len(args) != 1 || (args[0] != "login" && args[0] != "logout" && args[0] != "check") {
		fmt.Fprintln(stderr, authUsage)
		return 2
	}
	s, err := config.Current()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse auth:", err)
		return 2
	}
	if args[0] == "check" {
		if s.Provider != "opencode-go" {
			fmt.Fprintln(stderr, "diffuse auth check: only OpenCode Go supports this check. Use 'diffuse doctor' for local checks.")
			return 2
		}
		key, source, err := s.Credential()
		if err == nil && key == "" {
			err = errors.New(source)
		}
		if err == nil {
			fmt.Fprintln(out, "Checking OpenCode Go usage · "+source)
			err = checkGo(key, &http.Transport{DisableKeepAlives: true})
		}
		if err != nil {
			fmt.Fprintln(stderr, "diffuse auth check:", err)
			return 1
		}
		fmt.Fprintln(out, "OpenCode Go accepted the key. All three usage windows are available.")
		return 0
	}
	path, err := s.KeyPath()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse auth:", err)
		return 2
	}
	if path == "" {
		fmt.Fprintf(stderr, "diffuse auth: this configuration uses %s only\n", s.APIKeyEnv)
		return 2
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
	if !term.Interactive() {
		fmt.Fprintln(stderr, "diffuse auth login: enter the key at a terminal or set "+s.APIKeyEnv)
		return 2
	}
	fmt.Fprintf(stderr, "Save or replace the %s key in %s (unencrypted, mode 0600).\n", s.Provider, term.Text(path))
	if override {
		fmt.Fprintln(stderr, s.APIKeyEnv+" takes precedence. Unset it to use the saved key.")
	}
	data, err := term.Password(os.Stdin, stderr, "API key (hidden): ")
	if err != nil || len(data) == 0 {
		fmt.Fprintln(stderr, "No key saved.")
		return 1
	}
	if err := s.SaveKey(data); err != nil {
		fmt.Fprintln(stderr, "diffuse auth login:", err)
		return 1
	}
	fmt.Fprintln(out, "Saved a local key for "+s.Provider+".")
	if s.Provider == "opencode-go" && !override {
		fmt.Fprintln(out, "Run 'diffuse auth check' to verify Go access.")
	}
	return 0
}

func checkGo(key string, transport http.RoundTripper) error {
	client := http.Client{
		Transport: transport, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequest(http.MethodGet, "https://opencode.ai/inference/go/v1/usage", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "diffuse/"+Version())
	res, err := client.Do(req)
	if err != nil {
		return errors.New("could not reach the OpenCode Go usage service")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 401:
		return errors.New("OpenCode rejected the key (401). Check the active key or replace it")
	case 403:
		return errors.New("OpenCode denied Go access (403). Check the workspace and subscription")
	case 429:
		return errors.New("OpenCode rate-limited the usage request (429). Try again later")
	default:
		return fmt.Errorf("could not verify access (HTTP %d)", res.StatusCode)
	}
	var payload struct {
		Usage map[string]struct {
			Status   string
			Percent  *int
			ResetsAt time.Time
		}
	}
	invalid := errors.New("unexpected OpenCode Go usage response")
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, &payload) != nil {
		return invalid
	}
	for _, name := range []string{"rolling", "weekly", "monthly"} {
		meter := payload.Usage[name]
		if meter.Percent == nil || *meter.Percent < 0 || *meter.Percent > 100 || meter.ResetsAt.IsZero() {
			return invalid
		}
		switch meter.Status {
		case "ok":
		case "rate-limited":
			return fmt.Errorf("OpenCode accepted the key, but the %s window is rate-limited until %s", name, meter.ResetsAt.Format(time.RFC3339))
		default:
			return invalid
		}
	}
	return nil
}
