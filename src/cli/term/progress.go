package term

import (
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/x/ansi"
)

var orbit = spinner.Spinner{
	Frames: []string{"◐", "◓", "◑", "◒"},
	FPS:    80 * time.Millisecond,
}

// Animated reports whether this terminal supports live progress.
func (t *Term) Animated() bool {
	return t.tty && t.color && os.Getenv("CI") == ""
}

// HideCursor spans a noninteractive sequence of steps. Defer the returned
// function so the cursor is restored on completion, cancellation or error.
func (t *Term) HideCursor() func() {
	if !t.Animated() {
		return func() {}
	}
	fmt.Fprint(t.out, ansi.HideCursor)
	return func() { fmt.Fprint(t.out, ansi.ShowCursor) }
}

// Working owns one output line without taking control of stdin. Call the
// returned function before printing a result or opening a prompt.
func (t *Term) Working(label string) func() {
	return t.working(label, " ")
}

// WorkingStep aligns a temporary activity indicator with the connected steps.
func (t *Term) WorkingStep(label string) func() {
	return t.working(label, "  ")
}

func (t *Term) working(label, gap string) func() {
	return t.Progress(func(spin string, age time.Duration, width, _ int) string {
		elapsed := ""
		if seconds := int(age.Seconds()); seconds >= 10 {
			elapsed = fmt.Sprintf("  %ds", seconds)
		}
		room := width - len(indent) - 1 - len(gap) - len(elapsed)
		return indent + spin + gap + truncate(label, room) + t.Dim(elapsed)
	})
}

// Progress redraws a temporary inline view without taking stdin. Render runs on
// the animation goroutine and must fit the supplied dimensions. Stop before printing.
func (t *Term) Progress(render func(string, time.Duration, int, int) string) func() {
	if !t.Animated() {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	start := time.Now()
	go func() {
		defer close(done)
		select {
		case <-stop:
			return
		case <-time.After(200 * time.Millisecond):
		}
		motion := spinner.New(spinner.WithSpinner(orbit), spinner.WithStyle(t.accent))
		tick := time.NewTicker(orbit.FPS)
		defer tick.Stop()
		var previous, clear string
		for {
			width, height := t.Size()
			if width == 0 {
				width = 80
			}
			if height == 0 {
				height = 24
			}
			if width >= 16 {
				frame := render(motion.View(), time.Since(start), width-1, height)
				header, body, _ := strings.Cut(frame, "\n")
				output := "\r" + header + ansi.EraseLineRight
				clear = ansi.EraseEntireLine
				if body != previous {
					if body != "" {
						output += "\r\n" + strings.ReplaceAll(body, "\n", ansi.EraseLineRight+"\r\n")
					}
					output += ansi.EraseScreenBelow
					if body != "" {
						output += ansi.CursorUp(1 + strings.Count(body, "\n"))
					}
					previous = body
				}
				if body != "" {
					clear = ansi.EraseScreenBelow
				}
				fmt.Fprint(t.out, output+"\r")
			} else if clear != "" {
				fmt.Fprint(t.out, clear)
				previous, clear = "", ""
			}
			select {
			case <-stop:
				fmt.Fprint(t.out, clear)
				return
			case now := <-tick.C:
				motion, _ = motion.Update(spinner.TickMsg{Time: now})
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}
