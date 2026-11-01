// Package logtail shows the end of a job's log on its status page.
package logtail

import "strings"

// Last returns the last n lines of text, or all of them when there are fewer, and nil
// when n is not positive. A trailing newline does not start a line.
func Last(text string, n int) []string {
	text = strings.TrimSuffix(text, "\n")
	if text == "" || n <= 0 {
		return nil
	}
	lines := strings.Split(text, "\n")
	if n > len(lines) {
		n = len(lines)
	}
	return lines[len(lines)-n:]
}

// Excerpt is the block shown under a failed job: its last twenty lines.
func Excerpt(text string) string {
	return strings.Join(Last(text, 20), "\n")
}

// Failed reports whether the log's final line is the runner's failure marker.
func Failed(text string) bool {
	last := Last(text, 1)
	return len(last) == 1 && strings.HasPrefix(last[0], "FAILED:")
}
