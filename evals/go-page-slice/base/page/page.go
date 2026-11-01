package page

// Of returns the items of one page. Pages are numbered from 0.
func Of(items []string, number, size int) []string {
	start := number * size
	if start >= len(items) {
		return nil
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}
