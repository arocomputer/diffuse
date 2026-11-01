package main

import (
	"bytes"
	"strings"
	"testing"
)

// An unknown command or flag exits 2 with a usage hint and prints nothing on stdout.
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
		var stdout, stderr bytes.Buffer
		if code := run(test.args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), test.hint) {
			t.Fatalf("args %v: exit %d, stdout %q, stderr %q", test.args, code, stdout.String(), stderr.String())
		}
	}
}
