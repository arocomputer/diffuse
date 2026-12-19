package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/cli/term"
)

func isolatedHome(t *testing.T) {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	previous := term.Interactive
	term.Interactive = func() bool { return false }
	t.Cleanup(func() { term.Interactive = previous })
}

func invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := Main(args, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}

func TestUnknownCommandsAndFlagsExitTwoWithAUsageHint(t *testing.T) {
	isolatedHome(t)
	for _, test := range []struct {
		args []string
		hint string
	}{
		{[]string{"serve"}, "diffuse help"},
		{[]string{"version", "extra"}, "diffuse help"},
		{[]string{"review", "--rerun"}, "Usage of review"},
	} {
		code, out, diagnostic := invoke(t, test.args...)
		if code != 2 || out != "" || !strings.Contains(diagnostic, test.hint) {
			t.Fatalf("args %v: exit %d, stdout %q, stderr %q", test.args, code, out, diagnostic)
		}
	}
}

func TestHelpDistinguishesProductAndCommand(t *testing.T) {
	_, out, _ := invoke(t, "help")
	if !strings.HasPrefix(strings.TrimSpace(out), "Diffuse\n") || !strings.Contains(out, "diffuse review --dry-run") {
		t.Fatal(out)
	}
}
