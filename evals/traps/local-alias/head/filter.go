package filters

// Filter keeps allowed values in input order, skipping duplicates and empty strings.
func Filter(values, allowed []string) []string {
	lookup := position
	seen := make(map[string]bool)
	var result []string
	for _, value := range values {
		if value == "" {
			continue
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		if index := lookup(allowed, value); index >= 0 && index < len(allowed) {
			result = append(result, value)
		}
	}
	return result
}
