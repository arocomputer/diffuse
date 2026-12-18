package engine

import (
	"strings"
	"testing"
)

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

func TestTailKeepsCompleteEventsAfterCompaction(t *testing.T) {
	var tail Tail
	tail.Write([]byte(strings.Repeat("a\n", MaxLog) + "b\n"))
	want := "…\n" + strings.Repeat("a\n", MaxLog/2-1) + "b\n"
	if got := tail.String(); got != want {
		t.Fatalf("expected a truncation marker and %d whole events, got %d bytes starting with %.8q", MaxLog/2, len(got), got)
	}
}
