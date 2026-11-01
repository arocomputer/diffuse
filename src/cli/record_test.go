package main

import (
	"bytes"
	"flag"
	"slices"
	"strings"
	"testing"
)

func TestParseInterspersedAcceptsFlagsBeforeAndAfterTheID(t *testing.T) {
	for _, args := range [][]string{{"abc", "--format", "json"}, {"--format", "json", "abc"}, {"--format=json", "abc"}} {
		flags := flag.NewFlagSet("test", flag.ContinueOnError)
		format := flags.String("format", "text", "")
		positional, err := parseInterspersed(flags, args)
		if err != nil || !slices.Equal(positional, []string{"abc"}) || *format != "json" {
			t.Fatalf("args %v: positional %v, format %q, err %v", args, positional, *format, err)
		}
	}
}

func TestRecordCommandRejectsBadArgumentsAndHasOwnHelp(t *testing.T) {
	isolatedHome(t)
	for _, args := range [][]string{{"show", "a", "b"}, {"list", "extra"}, {"status", "a", "--commit", "b"}, {"show", "--format", "yaml"}, {"prune", "--keep", "-1"}} {
		var out, diagnostic bytes.Buffer
		if code := recordCommand(args, &out, &diagnostic); code != 2 || out.Len() != 0 {
			t.Fatalf("args %v: code %d, output %q", args, code, out.String())
		}
	}
	var out, diagnostic bytes.Buffer
	if code := recordCommand([]string{"show", "--help"}, &out, &diagnostic); code != 0 || !strings.Contains(diagnostic.String(), "Usage: diffuse review show [ID]") {
		t.Fatalf("help: code %d, %q", code, diagnostic.String())
	}
}

func TestDebugCommandRequiresCaptureSubcommand(t *testing.T) {
	var out, diagnostic bytes.Buffer
	for _, args := range [][]string{{"debug"}, {"debug", "other"}, {"capture"}} {
		if code := run(args, &out, &diagnostic); code != 2 || out.Len() != 0 {
			t.Fatalf("args %v: code %d", args, code)
		}
	}
}
