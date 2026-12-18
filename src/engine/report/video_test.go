package report

import (
	"strings"
	"testing"
)

func TestSitePinsTheOriginAndRecordingDestination(t *testing.T) {
	for _, site := range []string{"http://example.com:3000", "http://127.0.0.1:8080/private", "http://127.0.0.1:0", "http://127.0.0.1:8080@other.test"} {
		if CheckSite(site, "") == nil {
			t.Fatalf("accepted %q", site)
		}
	}
	const site = "http://127.0.0.1:3000"
	for _, base := range []string{"http://media.example.test", "https://user@media.example.test", "https://media.example.test/?key=x", "https://media.example.test/)\n[link](https://elsewhere.test"} {
		f := Finding{Recording: strings.Repeat("a", 64) + ".webm", VideoBase: base}
		if CheckSite(site, base) == nil || f.VideoLink() != "" {
			t.Fatalf("accepted %q", base)
		}
	}
}
