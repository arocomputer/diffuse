package filters

func position(items []string, target string) int {
	for i, item := range items {
		if item == target {
			return i
		}
	}
	return len(items)
}
