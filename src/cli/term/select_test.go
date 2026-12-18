package term

import (
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSelectMovesWrapsAndCollapsesToTheChosenLine(t *testing.T) {
	choices := []Choice{{Label: "One"}, {Label: "Two", Note: "key found"}, {Label: "Three"}}
	m := newMenu(With(io.Discard, true, false), "Pick", choices, 0, false, nil)
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if frame := m.View().Content; !strings.Contains(frame, "key found") || !strings.Contains(frame, "❯ Three") {
		t.Fatalf("missing note or selection after wrapping: %q", frame)
	}
	m.Update(tea.KeyPressMsg{Text: "k"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if frame := m.View().Content; !m.confirmed || frame != "  ✔ Pick  Two\n" {
		t.Fatalf("expected one line in scrollback: %q", frame)
	}
}

func TestSelectNeedsARealTerminal(t *testing.T) {
	if _, err := With(io.Discard, false, false).Select("Pick", []Choice{{Label: "One"}}, 0, nil); err != ErrNotInteractive {
		t.Fatalf("got %v", err)
	}
}

func TestMenuResizeKeepsSelectionVisibleWithoutWrapping(t *testing.T) {
	choices := make([]Choice, 12)
	choices[11] = Choice{Label: "東京", Detail: strings.Repeat("界", 30), Note: "connected"}
	m := newMenu(With(io.Discard, true, true), "Provider", choices, 11, false, nil)
	m.Update(tea.WindowSizeMsg{Width: 32, Height: 8})
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) >= 8 || !strings.Contains(strings.Join(lines, "\n"), "東京") {
		t.Fatalf("selection scrolled off screen: %q", lines)
	}
	for _, line := range lines {
		if Cells(line) >= 32 {
			t.Fatalf("menu row wraps: %q", line)
		}
	}
}
