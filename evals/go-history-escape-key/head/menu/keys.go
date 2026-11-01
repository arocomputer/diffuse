// Package menu draws a one-column chooser in a raw-mode terminal.
package menu

import (
	"bufio"
	"io"
)

// Key is one decoded keypress.
type Key int

const (
	KeyOther Key = iota
	KeyUp
	KeyDown
	KeyEnter
	KeyCancel
)

// ReadKey decodes one buffered raw-terminal key: arrows, k/j, Enter or Esc/q/Ctrl-C.
func ReadKey(r *bufio.Reader) (Key, error) {
	input, err := r.Peek(1)
	size := 1
	if err == nil && input[0] == 0x1b && r.Buffered() > 1 {
		size = 3
		input, err = r.Peek(size)
	}
	if err != nil {
		return KeyOther, err
	}
	r.Discard(size)
	switch string(input) {
	case "\x1b", "q", "\x03":
		return KeyCancel, nil
	case "\x1b[A", "k":
		return KeyUp, nil
	case "\x1b[B", "j":
		return KeyDown, nil
	case "\r", "\n":
		return KeyEnter, nil
	}
	return KeyOther, nil
}

// Choose lets the user pick one of count items, starting at the first. It returns the
// chosen index, or false when the user cancels.
func Choose(r io.Reader, count int, draw func(selected int)) (int, bool, error) {
	input := bufio.NewReader(r)
	selected := 0
	for {
		draw(selected)
		key, err := ReadKey(input)
		if err != nil {
			return 0, false, err
		}
		switch key {
		case KeyUp:
			selected = (selected + count - 1) % count
		case KeyDown:
			selected = (selected + 1) % count
		case KeyEnter:
			return selected, true, nil
		case KeyCancel:
			return 0, false, nil
		}
	}
}
