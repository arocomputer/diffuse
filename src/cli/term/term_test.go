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
	term.OK("Claude Code 2.1.314 installed", "298 MB")
	term.Fail("Signed in", "not yet")
	term.Warn("Sandbox", "none")
	term.Say("Next: %s", term.Code("diffuse review"))
	want := "\n  diffuse setup\n\n  ok Claude Code 2.1.314 installed  298 MB\n  FAIL Signed in  not yet\n  warn Sandbox  none\n  Next: diffuse review\n"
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

func TestProgressDrawsABarOnTerminalsAndOneLineElsewhere(t *testing.T) {
	var live bytes.Buffer
	p := With(&live, true, false).Progress("Downloading Claude Code", "Claude Code 2.1.314")
	p.Update(150_000_000, 300_000_000)
	p.Done("298 MB, checksum verified")
	got := live.String()
	if !strings.Contains(got, "████████████░░░░░░░░░░░░") || !strings.Contains(got, " 50%") || !strings.Contains(got, "150 MB / 300 MB") || !strings.Contains(got, "✔ Claude Code 2.1.314") {
		t.Fatalf("live = %q", got)
	}
	var plain bytes.Buffer
	q := With(&plain, false, false).Progress("Downloading Claude Code", "Claude Code 2.1.314")
	q.Update(1, 2)
	q.Done("298 MB")
	if plain.String() != "  ok Claude Code 2.1.314  298 MB\n" {
		t.Fatalf("plain = %q", plain.String())
	}
}

func TestQuoteIndentsAndDropsBlankLines(t *testing.T) {
	var out bytes.Buffer
	With(&out, false, false).Quote("one\r\n\n  \ntwo\n")
	if out.String() != "      one\n      two\n" {
		t.Fatalf("got %q", out.String())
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
