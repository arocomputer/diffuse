package search

import "strings"

// matches returns the names containing the query in their original order.
func matches(names []string, query string) []string {
	hits := make([]string, 0)
	for _, name := range names {
		if strings.Contains(name, query) {
			hits = append(hits, name)
		}
	}
	return hits
}
