package term

import (
	"io"
	"testing"
)

func TestSearchKeepsChoiceIdentityAcrossFilters(t *testing.T) {
	choices := []Choice{{Label: "a/one"}, {Label: "b/qwen"}, {Label: "b/kimi"}}
	term := With(io.Discard, true, false)
	checked := []bool{false, false, true}
	_, err := term.searchLoop("Models", choices, 0, checked, 80, 24, scripted(
		parseKeys([]byte("QWEN "), true), []key{keyEscape}, parseKeys([]byte("kimi \r"), true)))
	if err != nil || checked[0] || !checked[1] || checked[2] {
		t.Fatal("incorrect shortlist", checked, err)
	}
	_, err = term.searchLoop("Models", choices, 0, checked, 80, 24, scripted(
		parseKeys([]byte("one \x03"), true)))
	if err != ErrCancelled || checked[0] || !checked[1] {
		t.Fatal("cancel changed the shortlist")
	}
	got, err := term.searchLoop("Default", choices, 0, nil, 80, 24, scripted(
		parseKeys([]byte("nomatch\r"), true), []key{keyEscape}, parseKeys([]byte("b/\x1b[B\r"), true)))
	if err != nil || got != 2 {
		t.Fatal("incorrect filtered result", got, err)
	}
}
