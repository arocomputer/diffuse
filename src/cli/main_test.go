package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestUnimplementedCommandsFail prevents the scaffold from claiming a review ran.
func TestUnimplementedCommandsFail(t *testing.T) {
	for _, args := range [][]string{{"review"}, {"serve"}, {"version", "extra"}} {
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
	if code := run([]string{"capture", "--unknown"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("status %d; output %q", code, stdout.String())
	}
}
