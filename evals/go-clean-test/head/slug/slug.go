// Package slug turns titles into URL path segments.
package slug

import (
	"strconv"
	"strings"
)

// Make lowercases title, keeps ASCII letters and digits, and joins the runs between
// them with single hyphens. A title with no ASCII letters or digits gives "".
func Make(title string) string {
	var b strings.Builder
	pending := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if pending && b.Len() > 0 {
				b.WriteByte('-')
			}
			pending = false
			b.WriteRune(r)
			continue
		}
		pending = true
	}
	return b.String()
}

// Unique returns slug, or slug with the smallest suffix "-2", "-3", ... that taken
// does not contain.
func Unique(slug string, taken map[string]bool) string {
	if !taken[slug] {
		return slug
	}
	for n := 2; ; n++ {
		candidate := slug + "-" + strconv.Itoa(n)
		if !taken[candidate] {
			return candidate
		}
	}
}
