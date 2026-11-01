package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestUnimplementedCommandsFail keeps unsupported service commands explicit.
func TestUnimplementedCommandsFail(t *testing.T) {
	for _, args := range [][]string{{"serve"}, {"version", "extra"}, {"database", "migrate"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit = %d, want 2", code)
			}
			if stdout.Len() != 0 || !strings.Contains(stderr.String(), "unsupported command") {
				t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
			}
		})
	}
}

// TestRemovedCommandsAndFlagsAreRejected keeps the surface small: per-run provider
// overrides, result reuse, verification, debug and eval are not part of the CLI.
func TestRemovedDurableReviewFlagsAreRejected(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{"review", "cancel", "abc"}, {"review", "--database-env", "X"}, {"review", "--rerun"}, {"review", "--verify"}, {"review", "--endpoint", "https://x.example/chat"}, {"review", "--model", "m"}, {"review", "--timeout", "1m"}, {"review", "--max-requests", "3"}, {"review", "--profile", "x"}, {"review", "status"}, {"review", "list"}, {"review", "prune"}, {"init"}, {"settings"}, {"login"}, {"debug", "capture"}, {"eval"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
			t.Fatalf("args %v: code %d", args, code)
		}
	}
}
