package main

import (
	"bytes"
	"flag"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/store"
)

func TestCompletionsCoverEveryCommandAndTheRealReviewFlags(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		code, out, _ := invoke(t, "completions", shell)
		if code != 0 {
			t.Fatalf("%s: exit %d", shell, code)
		}
		for _, c := range catalog {
			if !strings.Contains(out, c.name) {
				t.Errorf("%s completion lacks command %q", shell, c.name)
			}
		}
	}
	if code, _, _ := invoke(t, "completions", "powershell"); code != 2 {
		t.Fatal("an unsupported shell must exit 2")
	}
	// The completion list must match review's actual flags, so it cannot drift.
	var help bytes.Buffer
	flagSet := flag.NewFlagSet("review", flag.ContinueOnError)
	flagSet.SetOutput(&help)
	review([]string{"-h"}, &bytes.Buffer{}, &help)
	real := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^\s+-([a-z-]+)`).FindAllStringSubmatch(help.String(), -1) {
		real["--"+match[1]] = true
	}
	listed := map[string]bool{}
	for _, name := range reviewFlagNames {
		listed[name] = true
	}
	for name := range real {
		if !listed[name] {
			t.Errorf("review has %s but the completions do not", name)
		}
	}
	for name := range listed {
		if !real[name] {
			t.Errorf("the completions list %s but review has no such flag", name)
		}
	}
}

// TestCompletionsOfferEveryReviewerAndProvider pins value completion for setup's
// --reviewer and --provider in each shell: the line completing each flag lists every value.
func TestCompletionsOfferEveryReviewerAndProvider(t *testing.T) {
	values := map[string][]string{"reviewer": {"diffuse", "claude", "codex"}, "provider": {store.Custom}}
	for _, p := range store.All() {
		values["provider"] = append(values["provider"], p.ID)
	}
	for shell, marker := range map[string]string{"bash": `"setup --%s"`, "zsh": `'setup --%s'`, "fish": `setup' -l %s -x`} {
		_, out, _ := invoke(t, "completions", shell)
		for flag, want := range values {
			var line string
			for l := range strings.Lines(out) {
				if strings.Contains(l, fmt.Sprintf(marker, flag)) {
					line = l
				}
			}
			words := strings.Fields(strings.NewReplacer(`"`, " ", "'", " ", ";", " ").Replace(line))
			for _, value := range want {
				if !slices.Contains(words, value) {
					t.Errorf("%s: --%s does not complete %q: %q", shell, flag, value, line)
				}
			}
		}
	}
}
