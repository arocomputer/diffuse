package manage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aro.computer/ai/credentials"
	"github.com/arocomputer/diffuse/src/cli/term"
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
	if _, err := configuredReviewer(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"doctor", "--format", "json"}, {"login", "--list"}, {"paths"}, {"uninstall", "--dry-run"}} {
		want := "auth.json"
		if args[0] == "doctor" || args[0] == "login" {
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
	if _, err := configuredReviewer(); err == nil {
		t.Fatal("silently ignored an invalid override")
	}
	t.Setenv("OPENCODE_API_KEY", "override")
	if key, _, err := s.Credential(); err != nil || key != "override" {
		t.Fatal("environment should take precedence")
	}
	if code, out, _ := invoke(t, "logout"); code != 0 || !strings.Contains(out, "still set") || exists(path) {
		t.Fatal("logout left saved key or hid active override")
	}
	t.Setenv("OPENCODE_API_KEY", "")
	if _, err := configuredReviewer(); err == nil {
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
	if code, _, _ := invoke(t, "login", "opencode-go"); code == 0 {
		t.Fatal("read from a pipe")
	}
	if code, out, msg := invoke(t, "login", "opencode-go", "synthetic"); code == 0 || strings.Contains(out+msg, "synthetic") {
		t.Fatal("accepted or printed positional secret")
	}
	path, _ := s.KeyPath()
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := configuredReviewer(); err == nil {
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
	if _, err := configuredReviewer(); err == nil {
		t.Fatal("followed linked key")
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveKey("new"); err == nil {
		t.Fatal("saved a key in a Git checkout")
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
		if code, _, msg := invoke(t, "login", "--migrate"); code != 0 || exists(old) {
			t.Fatalf("migration failed %v", msg)
		}
	}
	if code, out, _ := invoke(t, "login", "--list"); code != 0 || out != "anthropic\nopencode-go\n" {
		t.Fatal("unexpected saved providers")
	}
	if code, out, _ := invoke(t, "doctor", "anthropic"); code != 0 || !strings.Contains(out, "anthropic") || strings.Contains(out, "fixture") {
		t.Fatal("unexpected offline check")
	}
	if code, _, _ := invoke(t, "logout", "anthropic"); code != 0 {
		t.Fatal("logout failed")
	}
	current, err := config.Current()
	if err != nil || current.Provider != s.Provider {
		t.Fatal("reviewer changed")
	}
	if key, _, err := current.Credential(); err != nil || key != "synthetic" {
		t.Fatal("logout affected another account")
	}
	if code, out, _ := invoke(t, "login", "--list"); code != 0 || out != "opencode-go\n" {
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
	if code, out, msg := invoke(t, "login", "--migrate"); code == 0 || strings.Contains(out+msg, "different") {
		t.Fatal("unsafe conflict handling")
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "different" {
		t.Fatal("lost previous key")
	}
	if key, _, err := s.Credential(); err != nil || key != "synthetic" {
		t.Fatal("stored key replaced")
	}
}

func TestLoginVerifiesBeforeReplacing(t *testing.T) {
	s := savedGo(t)
	t.Setenv("OPENCODE_API_KEY", "override")
	var output strings.Builder
	calls := 0
	prompt := func() (string, error) { return "replacement", nil }
	verify := func(ctx context.Context, provider, key string) error {
		if provider != "opencode-go" || key != "replacement" {
			t.Fatal("verified a different key")
		}
		calls++
		if calls <= 3 {
			return credentials.ErrRejected
		}
		if calls == 4 {
			return errors.New("service offline")
		}
		return nil
	}
	for _, want := range []int{3, 4, 5} {
		err := verifyAndSave(s, &output, false, prompt, verify)
		if (err == nil) != (want == 5) || calls != want || strings.Contains(output.String(), "replacement") {
			t.Fatal("unexpected login outcome", want, err)
		}
		t.Setenv("OPENCODE_API_KEY", "")
		key, _, err := s.Credential()
		if err != nil || want < 5 && key != "synthetic" || want == 5 && key != "replacement" {
			t.Fatal("unexpected saved credential")
		}
		t.Setenv("OPENCODE_API_KEY", "override")
	}
}

func TestLoginOffersHostedProvidersAndDefaultsToCurrent(t *testing.T) {
	var shown [][]term.Choice
	var selected []int
	id, err := chooseLogin(scriptedPicker([]int{0}, &shown, &selected), "opencode-go", "")
	if err != nil || id != config.ChatGPT || shown[0][selected[0]].Label != "opencode" {
		t.Fatal("unexpected login choices")
	}
	for _, choice := range shown[0] {
		p, ok := config.Find(choice.Label)
		if !ok || p.Local || choice.Label == "opencode-go" {
			t.Fatalf("cannot log in to %s", choice.Label)
		}
	}
}

func TestNamedLogoutKeepsOtherProviderActive(t *testing.T) {
	goSettings := savedGo(t)
	path, _ := goSettings.KeyPath()
	if code, _, msg := invoke(t, "setup", "--provider", "openai"); code != 0 {
		t.Fatal(msg)
	}
	if code, _, msg := invoke(t, "logout", "opencode-go"); code != 0 || exists(path) {
		t.Fatalf("logout failed: %s", msg)
	}
	if s, err := config.Current(); err != nil || s.Provider != "openai" {
		t.Fatal("logout changed the active provider")
	}
}

func TestDoctorChatGPTRequiresPlanEvenWithOpenAIKey(t *testing.T) {
	isolatedHome(t)
	t.Setenv("OPENAI_API_KEY", "api-billing")
	if code, _, msg := invoke(t, "setup", "--provider", "chatgpt", "--model", "test"); code != 0 {
		t.Fatal(msg)
	}
	if code, out, _ := invoke(t, "doctor"); code != 1 || !strings.Contains(out, "diffuse login chatgpt") || strings.Contains(out, "api-billing") {
		t.Fatal("missing plan was not diagnosed")
	}
	if code, _, _ := invoke(t, "doctor", "--online"); code != 2 {
		t.Fatal("unexpected API key check for ChatGPT")
	}
}

func TestClaudeLeavesSignInToClaude(t *testing.T) {
	isolatedHome(t)
	dir := t.TempDir()
	script := "#!/bin/sh\ncase $1 in\n--version) echo '9.0.0 (Claude Code)' ;;\nauth) cat '" + dir + "/status' ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if code, _, msg := invoke(t, "setup", "--provider", "claude"); code != 0 {
		t.Fatal(msg)
	}
	for status, want := range map[string]string{`{"loggedIn":false}`: "Run 'claude auth login'", `{"loggedIn":true}`: "Claude Code 9.0.0 · signed in"} {
		if err := os.WriteFile(filepath.Join(dir, "status"), []byte(status), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, out, _ := invoke(t, "doctor"); !strings.Contains(out, want) {
			t.Errorf("%s: %s", status, out)
		}
	}
	if code, _, msg := invoke(t, "logout"); code != 2 || !strings.Contains(msg, "claude auth logout") {
		t.Fatalf("%d %s", code, msg)
	}
}

func TestClaudeLoginStartsItsOwnSignInWhenSignedOut(t *testing.T) {
	isolatedHome(t)
	term.Interactive = func() bool { return true } // isolatedHome restores it.
	dir := t.TempDir()
	script := "#!/bin/sh\ncd '" + dir + "'\ncase \"$*\" in\n--version) echo '9.0.0 (Claude Code)' ;;\n'auth status') cat status ;;\n'auth login') echo \"$OLDPWD\" > started; echo '{\"loggedIn\":true}' > status ;;\nesac\n"
	for name, text := range map[string]string{"claude": script, "status": `{"loggedIn":false}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	started := filepath.Join(dir, "started")
	if code, _, msg := invoke(t, "login", "claude", "--offline"); code != 1 || !strings.Contains(msg, "claude auth login") {
		t.Fatalf("offline: %d %s", code, msg)
	}
	if _, err := os.Stat(started); err == nil {
		t.Fatal("--offline started a sign-in")
	}
	code, _, msg := invoke(t, "login", "claude")
	if settings, err := config.Current(); code != 0 || err != nil || settings.Provider != config.Claude {
		t.Fatalf("%d %s %v", code, msg, err)
	}
	if code, out, _ := invoke(t, "login", "claude", "--offline"); code != 0 || strings.Contains(out, "doctor --online") {
		t.Fatalf("signed in, offline: %d %s", code, out)
	}
	where, _ := os.ReadFile(started)
	if cwd, _ := os.Getwd(); len(where) == 0 || strings.TrimSpace(string(where)) == cwd {
		t.Fatalf("sign-in ran in the checkout: %q", where)
	}
}

func TestOpenCodeLoginSelectsExistingBillingPreset(t *testing.T) {
	for _, tc := range []struct {
		input  string
		answer int
		want   string
	}{
		{"opencode", 0, "opencode"},
		{"opencode", 1, "opencode-go"},
		{"opencode-zen", -1, "opencode"},
		{"opencode-go", -1, "opencode-go"},
	} {
		var shown [][]term.Choice
		var selected []int
		id, err := chooseLogin(scriptedPicker([]int{tc.answer}, &shown, &selected), "opencode-go", tc.input)
		if err != nil || id != tc.want {
			t.Fatalf("%s choice %d: got %s, %v", tc.input, tc.answer, id, err)
		}
		if tc.input == "opencode" && (len(shown) != 1 || shown[0][0].Label != "Zen" || shown[0][1].Label != "Go" || selected[0] != 1) {
			t.Fatal("expected Zen and Go with the active plan selected")
		}
	}
}

func TestOpenCodePlanCancellationStopsLogin(t *testing.T) {
	var shown [][]term.Choice
	id, err := chooseLogin(scriptedPicker([]int{-1}, &shown, nil), "opencode", "opencode")
	if id != "" || !errors.Is(err, term.ErrCancelled) {
		t.Fatal("cancel selected a billing preset")
	}
}
