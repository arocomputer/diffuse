// Package update decides whether the installed agent is out of date.
package update

import (
	"strconv"
	"strings"
)

// Release is a published version of the agent.
type Release struct {
	Version string // dotted decimal, such as "1.12.0"
	URL     string
}

// compareVersions compares two dotted decimal versions numerically, returning -1, 0
// or 1. A missing or malformed part counts as zero.
func compareVersions(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(left) || i < len(right); i++ {
		x, y := part(left, i), part(right, i)
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}

func part(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(parts[i])
	return n
}

// Latest returns the newest of the releases, or false when there are none.
func Latest(releases []Release) (Release, bool) {
	if len(releases) == 0 {
		return Release{}, false
	}
	newest := releases[0]
	for _, r := range releases[1:] {
		if compareVersions(r.Version, newest.Version) > 0 {
			newest = r
		}
	}
	return newest, true
}

// NeedsUpdate reports whether latest is newer than the installed version.
func NeedsUpdate(installed string, latest Release) bool {
	return installed < latest.Version
}
