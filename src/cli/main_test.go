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

func TestCaptureRejectsUnknownArgumentsBeforeReadingRepository(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"debug", "capture", "--unknown"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("status %d; output %q", code, stdout.String())
	}
}

func TestCommittedCaptureRejectsUntrackedFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"debug", "capture", "--committed", "--include-untracked"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("status %d; output %q", code, stdout.String())
	}
}

func TestRemovedDurableReviewFlagsAreRejected(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{"review", "cancel", "abc"}, {"review", "--database-env", "X"}, {"review", "--scope", "s"}, {"review", "--job-key", "k"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
			t.Fatalf("args %v: code %d", args, code)
		}
	}
}
