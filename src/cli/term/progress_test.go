package term

import (
	"bytes"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestProgressSkipsFastWorkAndClearsBeforeResults(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("COLUMNS", "32")
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		ui := With(&out, true, true)
		ui.Working("Checking")()
		if out.Len() != 0 {
			t.Fatal("fast operation flashed a progress line")
		}
		stop := ui.Working("Reviewing")
		time.Sleep(10*time.Second + 250*time.Millisecond)
		stop()
		ui.OK("Done", "")
		if !strings.Contains(out.String(), "Reviewing") || !strings.Contains(out.String(), "10s") ||
			!strings.Contains(out.String(), "\r\x1b[2K  ") || !strings.HasSuffix(out.String(), "Done\n") {
			t.Fatalf("progress didn't yield the line: %q", out.String())
		}
	})
}

func TestCursorStaysHiddenBetweenStepsUntilTheResult(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("COLUMNS", "80")
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		ui := With(&out, true, true)
		restore := ui.HideCursor()
		ui.Begin("update")
		for _, label := range []string{"Checking releases", "Downloading"} {
			stop := ui.WorkingStep(label)
			time.Sleep(300 * time.Millisecond)
			stop()
		}
		ui.End("Updated")
		restore()
		raw := out.String()
		if !strings.HasPrefix(raw, ansi.HideCursor) || strings.Count(raw, ansi.HideCursor) != 1 ||
			!strings.HasSuffix(raw, "Updated\n"+ansi.ShowCursor) || strings.Count(raw, ansi.ShowCursor) != 1 {
			t.Fatalf("cursor visibility changed during update: %q", raw)
		}
	})
}
