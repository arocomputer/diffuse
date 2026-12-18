package report

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var recordingName = regexp.MustCompile(`^[a-f0-9]{64}\.webm$`)
var siteOrigin = regexp.MustCompile(`^http://127\.0\.0\.1:([1-9][0-9]{0,4})$`)
var videoPrefix = regexp.MustCompile(`^https://[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)*(/[a-zA-Z0-9_~-][a-zA-Z0-9._~-]*)*/?$`)

// CheckSite requires a single loopback origin and an optional operator-owned video link prefix.
func CheckSite(site, base string) error {
	if site == "" && base == "" {
		return nil
	}
	m := siteOrigin.FindStringSubmatch(site)
	if m == nil {
		return fmt.Errorf("--site requires http://127.0.0.1:PORT")
	}
	if port, _ := strconv.Atoi(m[1]); port > 65535 {
		return fmt.Errorf("invalid site port")
	}
	if base != "" && (!videoPrefix.MatchString(base) || len(base) > 300) {
		return fmt.Errorf("--video-url requires a short HTTPS directory without credentials, query or fragment")
	}
	return nil
}

// VideoLink renders a link only for a validated, operator-selected destination.
func (f Finding) VideoLink() string {
	if f.VideoBase == "" || !recordingName.MatchString(f.Recording) || !videoPrefix.MatchString(f.VideoBase) {
		return ""
	}
	return strings.TrimRight(f.VideoBase, "/") + "/" + f.Recording
}
