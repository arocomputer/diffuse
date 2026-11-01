package capture

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

var hunk = regexp.MustCompile(`^@@ -[0-9]+(?:,[0-9]+)? \+([0-9]+)(?:,[0-9]+)? @@`)

// addedLines reads only zero-context Git hunks; file names come from captured paths.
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
		if strings.HasPrefix(text, "+") {
			result = append(result, report.ChangedLine{Path: name, Line: line, Text: text[1:]})
			line++
		}
	}
	return result, nil
}
