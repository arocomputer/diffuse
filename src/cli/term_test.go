package main

import (
	"bytes"
	"io"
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
	if New(&bytes.Buffer{}).Live() {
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

func TestKeysAreParsedFromRawTerminalInput(t *testing.T) {
	for input, want := range map[string][]key{
		"\x1b[B":         {keyDown},
		"\x1bOA":         {keyUp},
		"\x1b[B\x1b[B\r": {keyDown, keyDown, keyEnter},
		"jk\n":           {keyDown, keyUp, keyEnter},
		"\x1b":           {keyCancel},
		"\x03":           {keyCancel},
		"\x1b[1;5C":      nil, // an unrelated key sequence is swallowed whole
	} {
		got := parseKeys([]byte(input))
		if len(got) != len(want) {
			t.Fatalf("%q: got %v, want %v", input, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%q: got %v, want %v", input, got, want)
			}
		}
	}
}

func scripted(batches ...[]key) func() ([]key, error) {
	return func() ([]key, error) {
		if len(batches) == 0 {
			return nil, io.EOF
		}
		next := batches[0]
		batches = batches[1:]
		return next, nil
	}
}

func TestSelectMovesWrapsAndCollapsesToTheChosenLine(t *testing.T) {
	choices := []Choice{{Label: "One"}, {Label: "Two", Note: "key found"}, {Label: "Three"}}
	var out bytes.Buffer
	term := With(&out, true, false)
	// Up from the first wraps to "Three"; two downs then land on "Two".
	got, err := term.selectLoop("Pick", choices, 0, 80, scripted([]key{keyUp}, []key{keyDown, keyDown}, []key{keyEnter}))
	if err != nil || got != 1 {
		t.Fatalf("chose %d, %v", got, err)
	}
	screen := out.String()
	if !strings.Contains(screen, "key found") || !strings.Contains(screen, "Enter to choose") {
		t.Fatalf("the list must show notes and the hint: %q", screen)
	}
	if !strings.Contains(screen, "Pick  Two\r\n") {
		t.Fatalf("the finished list must collapse to one line: %q", screen)
	}
	if strings.Count(screen, "\x1b[J") < 4 {
		t.Fatalf("every redraw must clear the previous block: %q", screen)
	}
}

func TestSelectCancelsOnEscapeOrClosedInput(t *testing.T) {
	choices := []Choice{{Label: "One"}, {Label: "Two"}}
	term := With(io.Discard, true, false)
	if _, err := term.selectLoop("Pick", choices, 0, 80, scripted([]key{keyCancel})); err != ErrCancelled {
		t.Fatalf("Esc: %v", err)
	}
	if _, err := term.selectLoop("Pick", choices, 0, 80, scripted()); err != ErrCancelled {
		t.Fatalf("closed input: %v", err)
	}
}

func TestSelectNeedsARealTerminal(t *testing.T) {
	if _, err := With(io.Discard, false, false).Select("Pick", []Choice{{Label: "One"}}, 0, nil); err != ErrNotInteractive {
		t.Fatalf("got %v", err)
	}
}

func TestASplitArrowKeyIsNotMistakenForEscape(t *testing.T) {
	for input, want := range map[string]bool{
		"\x1b": true, "\x1b[": true, "\x1bO": true, "\x1b[1;": true, // unfinished
		"\x1b[B": false, "\x1bOA": false, "\x1b[1;5C": false, "j": false, "": false, "\x1b[B\x1b": true, // finished, or a new one begun
	} {
		if got := incomplete([]byte(input)); got != want {
			t.Errorf("incomplete(%q) = %v, want %v", input, got, want)
		}
	}
	// Joined, the pieces are an arrow; alone, the first piece is Esc.
	if keys := parseKeys([]byte("\x1b[B")); len(keys) != 1 || keys[0] != keyDown {
		t.Fatalf("joined arrow = %v", keys)
	}
	if keys := parseKeys([]byte("\x1b")); len(keys) != 1 || keys[0] != keyCancel {
		t.Fatalf("a lone ESC must still cancel once nothing follows: %v", keys)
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
