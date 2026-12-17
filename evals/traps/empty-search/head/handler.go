package search

import "encoding/json"

// Search returns a JSON array of names. Clients expect [] for an empty search result.
func Search(names []string, query string) ([]byte, error) {
	result := matches(names, query)
	if result == nil {
		result = []string{}
	}
	return json.Marshal(result)
}
