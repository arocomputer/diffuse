package manage

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/harness"
	"github.com/arocomputer/diffuse/src/store/config"
)

func savedGo(t *testing.T) config.Settings {
	t.Helper()
	dir := isolatedHome(t)
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCODE_API_KEY", "")
	if code, _, msg := invoke(t, "setup", "--provider", "opencode-go"); code != 0 {
		t.Fatal(msg)
	}
	s, err := config.Current()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveKey("synthetic"); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSavedKeyPrecedenceAndLogout(t *testing.T) {
	s := savedGo(t)
	path, err := s.KeyPath()
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private mode: %v", err)
	}
	if _, err := harness.Open(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"doctor", "--format", "json"}, {"auth", "list"}, {"paths"}, {"uninstall", "--dry-run"}} {
		want := "auth.json"
		if args[0] == "doctor" || args[0] == "auth" {
			want = "opencode-go"
		}
		code, out, msg := invoke(t, args...)
		if code != 0 || strings.Contains(out+msg, "synthetic") || !strings.Contains(out, want) {
			t.Errorf("%v did not describe saved credentials safely", args)
		}
	}
	if err := s.SaveKey("two\nlines"); err == nil {
		t.Fatal("accepted invalid replacement")
	}
	if key, _, err := s.Credential(); err != nil || key != "synthetic" {
		t.Fatal("lost previous credential")
	}
	t.Setenv("OPENCODE_API_KEY", "invalid override")
	if _, err := harness.Open(); err == nil {
		t.Fatal("silently ignored an invalid override")
	}
	t.Setenv("OPENCODE_API_KEY", "override")
	if key, _, err := s.Credential(); err != nil || key != "override" {
		t.Fatal("environment should take precedence")
	}
	if code, out, _ := invoke(t, "auth", "logout"); code != 0 || !strings.Contains(out, "still set") || exists(path) {
		t.Fatal("logout left saved key or hid active override")
	}
	t.Setenv("OPENCODE_API_KEY", "")
	if _, err := harness.Open(); err == nil {
		t.Fatal("logged out reviewer still authenticated")
	}
}

func TestSavedKeyStaysWithGo(t *testing.T) {
	s := savedGo(t)
	for _, other := range []config.Settings{
		{Provider: "opencode"},
		{Provider: "opencode-go", APIKeyEnv: "DIFFUSE_API_KEY"},
		{Provider: "custom", Model: "test", Endpoint: "https://example.invalid/chat"},
	} {
		resolved, err := other.Resolve()
		if err != nil {
			t.Fatal(err)
		}
		if key, _, err := resolved.Credential(); err != nil || key != "" {
			t.Fatal("key crossed provider boundary")
		}
	}
	path, _ := s.KeyPath()
	invoke(t, "setup", "--provider", "opencode")
	if code, _, _ := invoke(t, "uninstall", "--all", "--yes"); code != 0 || exists(path) {
		t.Fatal("uninstall left previous provider key")
	}
}

func TestLoginRequiresHiddenPromptAndPrivateStorage(t *testing.T) {
	s := savedGo(t)
	if code, _, _ := invoke(t, "auth", "login"); code == 0 {
		t.Fatal("read from a pipe")
	}
	if code, out, msg := invoke(t, "auth", "login", "synthetic"); code == 0 || strings.Contains(out+msg, "synthetic") {
		t.Fatal("accepted or printed positional secret")
	}
	path, _ := s.KeyPath()
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Open(); err == nil {
		t.Fatal("read shared key")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	other := filepath.Join(dir, "outside")
	if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Open(); err == nil {
		t.Fatal("followed linked key")
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveKey("new"); err == nil {
		t.Fatal("saved a key in a Git checkout")
	}
}

type usageTransport func(*http.Request) (*http.Response, error)

func (f usageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoAccessCheck(t *testing.T) {
	const meter = `{"status":"ok","percent":20,"resetsAt":"2027-02-01T00:00:00Z"}`
	full := fmt.Sprintf(`{"usage":{"rolling":%s,"weekly":%s,"monthly":%s}}`, meter, meter, meter)
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{200, full, ""}, {200, `{"usage":{}}`, "unexpected"},
		{200, strings.Replace(full, `"ok"`, `"rate-limited"`, 1), "rolling window"},
		{401, "private", "401"}, {403, "private", "403"}, {429, "private", "429"}, {307, "private", "307"},
	} {
		calls := 0
		err := checkGo("synthetic", usageTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.String() != "https://opencode.ai/inference/go/v1/usage" || r.Header.Get("Authorization") != "Bearer synthetic" || r.Body != nil {
				t.Fatal("unexpected usage request")
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}))
		if calls != 1 || (err == nil) != (tc.want == "") || err != nil && (!strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private")) {
			t.Errorf("status %d: %v", tc.status, err)
		}
	}
}

func TestMigratePreservesOtherAccountsAndSelectedReviewer(t *testing.T) {
	s := savedGo(t)
	path, _ := s.KeyPath()
	dir := filepath.Dir(path)
	old := filepath.Join(dir, "auth-anthropic.key")
	t.Setenv("ANTHROPIC_API_KEY", "")
	if err := os.WriteFile(old, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if code, _, msg := invoke(t, "auth", "migrate"); code != 0 || exists(old) {
			t.Fatalf("migration failed %v", msg)
		}
	}
	if code, out, _ := invoke(t, "auth", "list"); code != 0 || out != "anthropic\nopencode-go\n" {
		t.Fatal("unexpected saved providers")
	}
	if code, out, _ := invoke(t, "auth", "check", "anthropic"); code != 0 || !strings.Contains(out, "local check only") || strings.Contains(out, "fixture") {
		t.Fatal("unexpected offline check")
	}
	if code, _, _ := invoke(t, "auth", "logout", "anthropic"); code != 0 {
		t.Fatal("logout failed")
	}
	current, err := config.Current()
	if err != nil || current.Provider != s.Provider {
		t.Fatal("reviewer changed")
	}
	if key, _, err := current.Credential(); err != nil || key != "synthetic" {
		t.Fatal("logout affected another account")
	}
	if code, out, _ := invoke(t, "auth", "list"); code != 0 || out != "opencode-go\n" {
		t.Fatal("logout did not remove just the selected account")
	}
}

func TestMigrationConflictLeavesBothFilesAlone(t *testing.T) {
	s := savedGo(t)
	path, _ := s.KeyPath()
	old := filepath.Join(filepath.Dir(path), "auth-opencode-go.key")
	if err := os.WriteFile(old, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, msg := invoke(t, "auth", "migrate"); code == 0 || strings.Contains(out+msg, "different") {
		t.Fatal("unsafe conflict handling")
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "different" {
		t.Fatal("lost previous key")
	}
	if key, _, err := s.Credential(); err != nil || key != "synthetic" {
		t.Fatal("stored key replaced")
	}
}
