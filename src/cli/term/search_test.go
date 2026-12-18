package term

import (
	"io"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSearchKeepsChoiceIdentityAcrossFilters(t *testing.T) {
	choices := []Choice{{Label: "a/one"}, {Label: "b/qwen"}, {Label: "b/kimi"}}
	checked := []bool{false, false, true}
	m := newMenu(With(io.Discard, true, false), "Models", choices, 0, true, checked)
	m.Update(tea.KeyPressMsg{Text: "q"})
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m.Update(tea.PasteMsg{Content: "KIMI"})
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if !slices.Equal(m.checked, []bool{false, true, false}) {
		t.Fatal("incorrect shortlist", m.checked)
	}
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !m.cancelled || m.View().Content != "" || !slices.Equal(checked, []bool{false, false, true}) {
		t.Fatal("cancel changed the shortlist")
	}
}

func TestSearchIgnoresEnterUntilAResultMatches(t *testing.T) {
	choices := []Choice{{Label: "first"}, {Label: "東京"}}
	m := newMenu(With(io.Discard, true, false), "Default", choices, 0, true, nil)
	m.Update(tea.PasteMsg{Content: "東京外"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.confirmed || !strings.Contains(m.View().Content, "No matches") {
		t.Fatal("empty results should keep search open")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.confirmed || m.matches[m.matchCursor] != 1 {
		t.Fatal("expected the matching choice's original index")
	}
}
