package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Choice is one entry of a Select. Detail is quiet text after the label; Note is a short
// highlighted fact such as "key found".
type Choice struct {
	Label, Detail, Note string
}

// ErrCancelled is returned when the person backs out with Esc or Ctrl-C.
var ErrCancelled = errors.New("cancelled")

// ErrNotInteractive is returned when a Select is attempted without a real terminal.
var ErrNotInteractive = errors.New("not an interactive terminal")

type key int

const (
	keyNone key = iota
	keyUp
	keyDown
	keyEnter
	keyCancel
)

// parseKeys turns a chunk of raw terminal input into keys. Arrow keys arrive as
// ESC [ A/B (or ESC O A/B in application mode); a lone ESC is Esc. j and k also move,
// Enter or Space chooses, and Ctrl-C, Ctrl-D, q and Esc cancel.
func parseKeys(b []byte) []key {
	var keys []key
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c == 0x1b:
			if i+2 < len(b) && (b[i+1] == '[' || b[i+1] == 'O') {
				switch b[i+2] {
				case 'A':
					keys = append(keys, keyUp)
				case 'B':
					keys = append(keys, keyDown)
				}
				i += 2
				// Skip any remaining parameter bytes of a longer sequence.
				for i+1 < len(b) && b[i+1] >= 0x30 && b[i+1] <= 0x3f {
					i++
				}
				continue
			}
			keys = append(keys, keyCancel)
		case c == '\r' || c == '\n' || c == ' ':
			keys = append(keys, keyEnter)
		case c == 0x03 || c == 0x04 || c == 'q':
			keys = append(keys, keyCancel)
		case c == 'k' || c == 'K':
			keys = append(keys, keyUp)
		case c == 'j' || c == 'J':
			keys = append(keys, keyDown)
		}
	}
	return keys
}

// Select shows a titled list on a terminal and returns the index chosen with the arrow
// keys and Enter. The block is redrawn in place and, once chosen, collapses to a single
// check-marked line, so a finished setup reads as a short record of what was decided.
// It needs a terminal on both ends; callers handle ErrNotInteractive by asking for a
// flag instead.
func (t *Term) Select(title string, choices []Choice, selected int, in *os.File) (int, error) {
	if !t.tty || in == nil || !term.IsTerminal(int(in.Fd())) {
		return 0, ErrNotInteractive
	}
	if len(choices) == 0 || selected < 0 || selected >= len(choices) {
		return 0, errors.New("nothing to choose from")
	}
	state, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return 0, ErrNotInteractive
	}
	defer term.Restore(int(in.Fd()), state)
	width := 80
	if w, _, err := term.GetSize(int(in.Fd())); err == nil && w > 20 {
		width = w
	}
	return t.selectLoop(title, choices, selected, width, func() ([]key, error) {
		buf := make([]byte, 0, 64)
		chunk := make([]byte, 32)
		for {
			n, err := in.Read(chunk)
			if err != nil {
				return nil, err
			}
			buf = append(buf, chunk[:n]...)
			// A key can arrive in pieces (over SSH, or across a read boundary). Give an
			// unfinished escape sequence a moment to complete before treating it as Esc.
			if !incomplete(buf) || len(buf) > 48 || !waitReadable(int(in.Fd()), escapeWait) {
				return parseKeys(buf), nil
			}
		}
	})
}

// escapeWait is how long a lone ESC waits for the rest of an arrow key.
const escapeWait = 100 * time.Millisecond

// waitReadable reports whether the descriptor has input within d.
func waitReadable(fd int, d time.Duration) bool {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, int(d.Milliseconds()))
	return err == nil && n > 0
}

// incomplete reports whether b ends partway through an escape sequence: a bare ESC, or
// ESC [ / ESC O with no final byte yet.
func incomplete(b []byte) bool {
	i := len(b) - 1
	for i >= 0 && b[i] != 0x1b {
		i--
	}
	if i < 0 {
		return false
	}
	tail := b[i:]
	switch {
	case len(tail) == 1:
		return true
	case tail[1] != '[' && tail[1] != 'O':
		return false
	case len(tail) == 2:
		return true
	}
	last := tail[len(tail)-1]
	return last >= 0x20 && last <= 0x3f // parameter or intermediate byte: more is coming
}

// selectLoop is Select without the terminal plumbing, so tests can script the keys.
func (t *Term) selectLoop(title string, choices []Choice, selected, width int, next func() ([]key, error)) (int, error) {
	drawn := 0
	// A frame is one write that moves up and overwrites the old lines in place, erasing
	// only what each line leaves behind, so a slow link never shows a blank list.
	render := func() {
		var frame strings.Builder
		if drawn > 0 {
			fmt.Fprintf(&frame, "\x1b[%dA", drawn)
		}
		lines := t.selectLines(title, choices, selected, width)
		frame.WriteString("\r")
		for _, line := range lines {
			frame.WriteString(line + "\x1b[K\r\n")
		}
		frame.WriteString("\x1b[J") // clear anything left below a shorter frame
		fmt.Fprint(t.out, frame.String())
		drawn = len(lines)
	}
	fmt.Fprint(t.out, "\x1b[?25l") // hide the cursor while choosing
	defer fmt.Fprint(t.out, "\x1b[?25h")
	render()
	for {
		keys, err := next()
		if err != nil {
			return 0, ErrCancelled
		}
		for _, k := range keys {
			switch k {
			case keyUp:
				selected = (selected + len(choices) - 1) % len(choices)
			case keyDown:
				selected = (selected + 1) % len(choices)
			case keyCancel:
				t.collapse(drawn, t.mark("warn"), title, "cancelled")
				return 0, ErrCancelled
			case keyEnter:
				t.collapse(drawn, t.mark("ok"), title, choices[selected].Label)
				return selected, nil
			}
		}
		render()
	}
}

// selectLines draws the title, the choices with the selected one marked, and the hint.
func (t *Term) selectLines(title string, choices []Choice, selected, width int) []string {
	longest := 0
	for _, c := range choices {
		if n := len([]rune(c.Label)); n > longest {
			longest = n
		}
	}
	lines := []string{indent + t.Bold(title), ""}
	for i, c := range choices {
		pointer, label := " ", fmt.Sprintf("%-*s", longest, c.Label)
		if i == selected {
			pointer, label = t.mark("ask"), t.style(cyan, label)
		}
		line := indent + pointer + " " + label
		if c.Detail != "" {
			room := width - len([]rune(indent)) - 4 - longest - 2
			line += "  " + t.Dim(truncate(c.Detail, room-len([]rune(c.Note))-2))
		}
		if c.Note != "" {
			line += "  " + t.style(green, c.Note)
		}
		lines = append(lines, line)
	}
	return append(lines, "", indent+t.Dim("↑/↓ to move · Enter to choose · Esc to cancel"))
}

// collapse erases the drawn block and leaves one summary line in its place.
func (t *Term) collapse(drawn int, mark, title, result string) {
	up := ""
	if drawn > 0 {
		up = fmt.Sprintf("\x1b[%dA", drawn)
	}
	fmt.Fprintf(t.out, "%s\r\x1b[J%s%s %s  %s\r\n", up, indent, mark, title, t.Dim(result))
}

func truncate(s string, room int) string {
	runes := []rune(s)
	if room < 8 || len(runes) <= room {
		if room < 8 {
			return ""
		}
		return s
	}
	return string(runes[:room-1]) + "…"
}
