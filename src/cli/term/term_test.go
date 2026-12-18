package term

import (
	"bytes"
	"os"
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

func TestNonTerminalDeviceUsesPlainOutput(t *testing.T) {
	t.Setenv("TERM", "xterm")
	t.Setenv("NO_COLOR", "")
	file, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if out := New(file); out.tty || out.Colored() {
		t.Fatal("unexpected terminal formatting for the null device")
	}
}

func TestPromptLeavesTheCursorAfterTheQuestion(t *testing.T) {
	var out bytes.Buffer
	With(&out, false, false).Prompt("Model name:")
	if out.String() != "  > Model name: " {
		t.Fatalf("got %q", out.String())
	}
}

func TestCallbackPromptMasksTheURLWithoutChangingIt(t *testing.T) {
	in, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	const address = "http://127.0.0.1:1455/auth/callback?code=private-code&state=private-state"
	_, err = write.WriteString(address + "\r")
	write.Close()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	got, err := readCallback(t.Context(), in, &out)
	if err != nil || got != address {
		t.Fatalf("callback was not received intact: %v", err)
	}
	if !strings.Contains(out.String(), "Paste callback URL: #") || strings.Contains(out.String(), "private-") {
		t.Fatal("expected a visible paste prompt with masked input")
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
