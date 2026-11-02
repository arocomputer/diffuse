package engine

import (
	"strings"
	"testing"
)

// A Tail keeps the end of a long stream, cut at a line, and marks the cut.
func TestTailKeepsTheEndOfALongStream(t *testing.T) {
	var tail Tail
	for i := 0; i < 3*MaxLog/16; i++ {
		tail.Write([]byte(strings.Repeat("x", 10) + " end\n"))
	}
	tail.Write([]byte("last line\n"))
	got := tail.String()
	if len(got) > MaxLog+8 || !strings.HasPrefix(got, "…\nxxxxxxxxxx end\n") || !strings.HasSuffix(got, "last line\n") {
		t.Fatalf("len %d, start %q, end %q", len(got), got[:24], got[len(got)-16:])
	}
}
