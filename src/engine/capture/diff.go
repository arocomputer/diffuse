package capture

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

var hunk = regexp.MustCompile(`^@@ -[0-9]+(?:,[0-9]+)? \+([0-9]+)(?:,[0-9]+)? @@`)

// addedLines reads the added lines out of Git unified hunks, with or without context
// lines; file names come from captured paths.
func addedLines(name string, patch []byte) ([]report.ChangedLine, error) {
	var result []report.ChangedLine
	line := 0
	inHunk := false
	for _, text := range strings.Split(string(patch), "\n") {
		if match := hunk.FindStringSubmatch(text); match != nil {
			var err error
			line, err = strconv.Atoi(match[1])
			if err != nil {
				return nil, err
			}
			inHunk = true
			continue
		}
		if !inHunk {
			continue
		}
		switch {
		case strings.HasPrefix(text, "+"):
			result = append(result, report.ChangedLine{Path: name, Line: line, Text: text[1:]})
			line++
		case strings.HasPrefix(text, " "):
			line++
		}
	}
	return result, nil
}

// unifiedDiff turns the patch Git produced for one captured file into the diff a
// reviewer reads: a header naming the repository path on each side (/dev/null for a
// side the file does not exist on) followed by Git's hunks unchanged.
func unifiedDiff(name string, inBase, inHead bool, patch []byte) string {
	before, after := "a/"+name, "b/"+name
	if !inBase {
		before = "/dev/null"
	}
	if !inHead {
		after = "/dev/null"
	}
	hunks := string(patch)
	if i := strings.Index(hunks, "\n@@"); i >= 0 {
		hunks = hunks[i+1:]
	}
	return "--- " + before + "\n+++ " + after + "\n" + hunks
}
