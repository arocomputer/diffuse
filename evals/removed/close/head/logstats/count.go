// Package logstats reports line counts for the log files a job produced.
package logstats

import (
	"bufio"
	"fmt"
	"os"
)

// maxLine is the longest log line counted; some jobs write long JSON lines.
const maxLine = 1 << 20

// CountLines returns the number of lines in each of the named files. A job can leave
// thousands of log files, and the dashboard counts them all on every refresh.
func CountLines(paths []string) (map[string]int, error) {
	counts := make(map[string]int, len(paths))
	for _, path := range paths {
		n, err := countFile(path)
		if err != nil {
			return nil, fmt.Errorf("count %s: %w", path, err)
		}
		counts[path] = n
	}
	return counts, nil
}

func countFile(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLine)
	n := 0
	for scanner.Scan() {
		n++
	}
	return n, scanner.Err()
}
