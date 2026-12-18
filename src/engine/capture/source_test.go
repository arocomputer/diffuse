package capture

import (
	"context"
	"strings"
	"testing"
)

func TestSourceIsFrozenAndExposesOnlyAdmittedBytes(t *testing.T) {
	snapshot := Snapshot{Files: map[string]File{"a": {Content: []byte("one\r\ntwo\n"), Mode: "100644"}}}
	source := NewSource(snapshot)
	snapshot.Files["a"].Content[0] = 'X'
	read, err := source.Read(context.Background(), "head", "a", 1, 1)
	if err != nil || len(read.Lines) != 1 || read.Lines[0].Text != "one\r" || !read.Truncated {
		t.Fatal("read did not preserve captured positions", read, err)
	}
	read, err = source.Read(context.Background(), "head", "a", 2, 10)
	if err != nil || len(read.Lines) != 1 || read.Lines[0].Line != 2 || read.Truncated {
		t.Fatal("incorrect pagination", read, err)
	}
	for _, name := range []string{"../a", "/etc/passwd", ".env"} {
		if _, err := source.Read(context.Background(), "head", name, 1, 1); err == nil {
			t.Fatal("read unadmitted path")
		}
	}
	if _, err := source.Read(context.Background(), "worktree", "a", 1, 1); err == nil {
		t.Fatal("read live source side")
	}
}

func TestSearchIsLiteralDeterministicAndExplicitlyBounded(t *testing.T) {
	source := NewSource(Snapshot{Files: map[string]File{"b": {Content: []byte("literal.*\n")}, "a": {Content: []byte(strings.Repeat("literal.*\n", 60))}, "binary": {Content: []byte("literal.*\x00")}}})
	read, err := source.Search(context.Background(), SearchQuery{Side: "head", Query: "literal.*", Prefix: ""})
	if err != nil || len(read.Lines) != 50 || read.Lines[0].Path != "a" || !read.Truncated {
		t.Fatal("search bounds/order wrong", read, err)
	}
	read, err = source.Search(context.Background(), SearchQuery{Side: "head", Query: "literal.*", Prefix: "b"})
	if err != nil || len(read.Lines) != 1 || read.Truncated {
		t.Fatal("path prefix not applied", read, err)
	}
	read, err = source.Search(context.Background(), SearchQuery{Side: "head", Query: "literal.+", Prefix: ""})
	if err != nil || len(read.Lines) != 0 {
		t.Fatal("query was interpreted as regex")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := source.Search(ctx, SearchQuery{Side: "head", Query: "literal", Prefix: ""}); err == nil {
		t.Fatal("search ignored cancellation")
	}
}

func TestOverlongLinesDoNotBlockPaginationOrHideLaterMatches(t *testing.T) {
	long := strings.Repeat("x", MaxToolBytes+1)
	source := NewSource(Snapshot{Files: map[string]File{"a": {Content: []byte("before\n" + long + "\nxafter\n")}}})
	ctx := context.Background()
	window, err := source.Read(ctx, "head", "a", 1, 3)
	if err != nil || !window.Truncated || len(window.Lines) != 1 {
		t.Fatal("window did not stop before the overlong line", window, err)
	}
	if _, err := source.Read(ctx, "head", "a", 2, 1); err == nil || !strings.Contains(err.Error(), "start=3") {
		t.Fatal("overlong line error does not say how to continue", err)
	}
	if next, err := source.Read(ctx, "head", "a", 3, 1); err != nil || next.Lines[0].Text != "xafter" {
		t.Fatal("pagination blocked past overlong line", next, err)
	}
	found, err := source.Search(ctx, SearchQuery{Side: "head", Query: "x", Prefix: ""})
	if err != nil || !found.Truncated || len(found.Lines) != 2 || len(found.Lines[0].Text) != clippedLineBytes || found.Lines[1].Line != 3 {
		t.Fatal("search hid or silently clipped matches", found, err)
	}
}
