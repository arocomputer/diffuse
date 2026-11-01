package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
)

func TestReviewRequiresExplicitValidProfileBeforeCapturingSource(t *testing.T) {
	for _, args := range [][]string{{}, {"--endpoint", "http://unsafe.example/chat", "--model", "model"}, {"--endpoint", "https://model.example/chat"}, {"--include-untracked"}, {"--format", "yaml"}, {"--unknown"}} {
		var out, diagnostic bytes.Buffer
		if code := review(args, &out, &diagnostic); code != 2 || out.Len() != 0 || strings.Contains(diagnostic.String(), "preparation failed") {
			t.Fatalf("args %v: code %d, diagnostic %q", args, code, diagnostic.String())
		}
	}
}

func TestReviewExitDistinguishesFindingsAndIncompleteExecution(t *testing.T) {
	for _, test := range []struct {
		outcome  core.Outcome
		findings int
		code     int
	}{{core.Completed, 0, 0}, {core.Completed, 1, 1}, {core.Partial, 0, 4}, {core.Partial, 1, 4}, {core.Failed, 0, 3}, {core.Cancelled, 0, 130}} {
		if code := reviewExit(core.ReviewReport{Outcome: test.outcome, Findings: make([]core.Finding, test.findings)}); code != test.code {
			t.Fatal("incorrect exit contract", test, code)
		}
	}
}

func TestReviewTextEscapesModelControlsAndRetainsCapturedEvidence(t *testing.T) {
	var out bytes.Buffer
	result := engine.ReviewResult{}
	result.Report = core.ReviewReport{Outcome: core.Partial, Reason: "Source excluded", Findings: []core.Finding{{Path: "a.go", Line: 2, Title: "bad\x1b[2J", Body: "impact\nforged status", Evidence: "captured\r"}}}
	if err := renderReview(&out, result, "text"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), `captured\r`) || !strings.Contains(out.String(), "partial") {
		t.Fatal("unsafe or misleading text", out.String())
	}
}

func TestTerminalTextKeepsPrintableUnicodeAndEscapesUnsafeContent(t *testing.T) {
	for input, want := range map[string]string{
		"naïve 日本語":   "naïve 日本語",
		"a\\b":        `a\\b`,
		"x\u202ey":    "x\\u202ey",
		"x\u200by":    "x\\u200by",
		"a\x1b[2Jb":   `a\x1b[2Jb`,
		"bad\xffbyte": `bad\xffbyte`,
	} {
		if got := terminalText(input); got != want {
			t.Errorf("terminalText(%q) = %q, want %q", input, got, want)
		}
	}
}
