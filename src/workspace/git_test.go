package workspace

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestOutputLimitCannotBeBypassedByIOCopy(t *testing.T) {
	output := &boundedOutput{remaining: 3}
	// Hide Reader's WriterTo so io.Copy exercises its destination selection.
	_, err := io.Copy(output, struct{ io.Reader }{strings.NewReader("too much output")})
	if err == nil || !output.exceeded || output.buffer.Len() != 0 {
		t.Fatal("accepted oversized output")
	}
}

func TestGitOutputLimitReturnsNoTruncatedResult(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	reader := gitReader{ctx: context.Background(), executable: git, directory: dir, home: dir}
	data, err := reader.run(1, "--version")
	if err == nil || data != nil {
		t.Fatal("accepted truncated Git output")
	}
}
