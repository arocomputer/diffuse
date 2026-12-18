package term

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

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
		got := parseKeys([]byte(input), false)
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
	if keys := parseKeys([]byte("\x1b[B"), false); len(keys) != 1 || keys[0] != keyDown {
		t.Fatalf("joined arrow = %v", keys)
	}
	if keys := parseKeys([]byte("\x1b"), false); len(keys) != 1 || keys[0] != keyCancel {
		t.Fatalf("a lone ESC must still cancel once nothing follows: %v", keys)
	}
}
