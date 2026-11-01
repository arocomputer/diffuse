// Package menu draws a one-column chooser in a raw-mode terminal.
package menu

import "io"

// Key is one decoded keypress.
type Key int

const (
	KeyOther Key = iota
	KeyUp
	KeyDown
	KeyEnter
	KeyCancel
)

// ReadKey reads one keypress from a terminal in raw mode: k and j move, Enter chooses,
// q or Ctrl-C cancels.
func ReadKey(r io.Reader) (Key, error) {
	var buf [1]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return KeyOther, err
	}
	switch buf[0] {
	case 'k':
		return KeyUp, nil
	case 'j':
		return KeyDown, nil
	case '\r', '\n':
		return KeyEnter, nil
	case 'q', 0x03:
		return KeyCancel, nil
	}
	return KeyOther, nil
}

// Choose lets the user pick one of count items, starting at the first. It returns the
// chosen index, or false when the user cancels.
func Choose(r io.Reader, count int, draw func(selected int)) (int, bool, error) {
	selected := 0
	for {
		draw(selected)
		key, err := ReadKey(r)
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
