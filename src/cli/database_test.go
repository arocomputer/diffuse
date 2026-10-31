package main

import (
	"bytes"
	"testing"
)

func TestDurableCommandsRequireExplicitDatabaseBeforeAccess(t *testing.T) {
	t.Setenv("DIFFUSE_DATABASE_URL", "")
	for _, args := range [][]string{{"database", "migrate"}, {"review", "show"}, {"review", "status", "not-an-id"}, {"review", "cancel", "not-an-id"}, {"review", "--scope", "scope"}, {"review", "--database-env", "DIFFUSE_DATABASE_URL", "--scope", "scope", "--job-key", "delivery"}} {
		var out, diagnostic bytes.Buffer
		if code := run(args, &out, &diagnostic); code != 2 || out.Len() != 0 {
			t.Fatalf("args %v: code %d, output %q", args, code, out.String())
		}
	}
}

func TestDurableHelpNeverConnectsOrInvokesModel(t *testing.T) {
	for _, args := range [][]string{{"database", "migrate", "--help"}, {"review", "show", "--help"}, {"review", "status", "--help"}, {"review", "cancel", "--help"}} {
		var out, diagnostic bytes.Buffer
		if code := run(args, &out, &diagnostic); code != 0 {
			t.Fatalf("args %v: code %d", args, code)
		}
	}
}
