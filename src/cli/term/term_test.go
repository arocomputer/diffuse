package term

import (
	"bytes"
	"strings"
	"testing"
)

func TestPlainOutputIsStableAndColorFree(t *testing.T) {
	var out bytes.Buffer
	term := With(&out, false, false)
	term.Heading("diffuse setup")
	term.OK("Reviewer", "chat-v1")
	term.Fail("API key", "missing")
	term.Warn("Model", "none")
	term.Say("Try %s", term.Code("diffuse review"))
	want := "\n  diffuse setup\n\n  ok Reviewer  chat-v1\n  FAIL API key  missing\n  warn Model  none\n  Try diffuse review\n"
	if out.String() != want {
		t.Fatalf("got %q", out.String())
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Fatal("plain output contained an escape sequence")
	}
}

func TestTerminalOutputUsesMarksAndColorOnlyWhenAsked(t *testing.T) {
	var out bytes.Buffer
	With(&out, true, true).OK("Ready", "detail")
	if s := out.String(); !strings.Contains(s, "✔") || !strings.Contains(s, "\x1b[32m") || !strings.Contains(s, "Ready") {
		t.Fatalf("got %q", s)
	}
	out.Reset()
	With(&out, true, false).OK("Ready", "")
	if s := out.String(); !strings.Contains(s, "✔") || strings.Contains(s, "\x1b") {
		t.Fatalf("a terminal without color must keep marks but drop escapes: %q", s)
	}
}

func TestNoColorAndDumbTerminalsAreHonored(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if New(&bytes.Buffer{}).color {
		t.Fatal("NO_COLOR ignored")
	}
	// A non-file writer is never treated as a terminal.
	if New(&bytes.Buffer{}).tty {
		t.Fatal("a buffer is not a terminal")
	}
}

func TestPromptLeavesTheCursorAfterTheQuestion(t *testing.T) {
	var out bytes.Buffer
	With(&out, false, false).Prompt("Model name:")
	if out.String() != "  > Model name: " {
		t.Fatalf("got %q", out.String())
	}
}

func TestWidthHonorsColumnsAndIsUnknownOffATerminal(t *testing.T) {
	t.Setenv("COLUMNS", "")
	if w := New(&bytes.Buffer{}).Width(); w != 0 {
		t.Fatalf("a buffer has no width, got %d", w)
	}
	t.Setenv("COLUMNS", "72")
	if w := New(&bytes.Buffer{}).Width(); w != 72 {
		t.Fatalf("COLUMNS ignored, got %d", w)
	}
	if With(&bytes.Buffer{}, true, false).Colored() || !With(&bytes.Buffer{}, true, true).Colored() {
		t.Fatal("Colored must follow the color capability")
	}
}

func TestTextKeepsPrintableUnicodeAndEscapesUnsafeContent(t *testing.T) {
	for input, want := range map[string]string{
		"naïve 日本語":   "naïve 日本語",
		"a\\b":        `a\\b`,
		"x\u202ey":    "x\\u202ey",
		"x\u200by":    "x\\u200by",
		"a\x1b[2Jb":   `a\x1b[2Jb`,
		"bad\xffbyte": `bad\xffbyte`,
		"\tx\ty":      "    x    y",
	} {
		if got := Text(input); got != want {
			t.Errorf("Text(%q) = %q, want %q", input, got, want)
		}
	}
}
