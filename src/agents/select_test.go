package agents

import (
	"regexp"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestNeedsKeyFollowsTheProviderTableAndLoopbackForCustom(t *testing.T) {
	for _, preset := range config.All() {
		resolved, err := (config.Settings{Kind: "diffuse", Provider: preset.ID, Model: "m"}).Resolve()
		if err != nil {
			t.Fatalf("%s: %v", preset.ID, err)
		}
		if NeedsKey(resolved) == preset.Local {
			t.Errorf("%s: hosted providers need a key, local servers do not", preset.ID)
		}
	}
	for endpoint, want := range map[string]bool{"http://127.0.0.1:8000/v1/chat/completions": false, "http://[::1]:8000/v1/chat/completions": false, "https://gateway.example/v1/chat/completions": true} {
		if got := NeedsKey(config.Settings{Kind: "diffuse", Provider: config.Custom, Endpoint: endpoint, Model: "m"}); got != want {
			t.Errorf("custom %s: NeedsKey %v, want %v", endpoint, got, want)
		}
	}
}

func TestPinnedBuildsAreWellFormed(t *testing.T) {
	hex64 := regexp.MustCompile(`^[a-f0-9]{64}$`)
	for name, s := range specs {
		if s.Version == "" || s.Label == "" || s.Binary == "" || len(s.Artifacts) < 4 {
			t.Errorf("%s: incomplete spec", name)
		}
		if (s.Helper == "") != (len(s.HelperArtifacts) == 0) || (s.Helper != "" && len(s.HelperArtifacts) != len(s.Artifacts)) {
			t.Errorf("%s: a helper needs a build for every platform the agent has", name)
		}
		all := map[string]share.Artifact{}
		for platform, a := range s.Artifacts {
			all[platform] = a
		}
		for platform, a := range s.HelperArtifacts {
			all["helper "+platform] = a
		}
		for platform, a := range all {
			if !strings.HasPrefix(a.URL, "https://") || !hex64.MatchString(a.SHA256) || !strings.Contains(a.URL, s.Version) {
				t.Errorf("%s %s: URL %q must be https and name version %s; sha %q", name, platform, a.URL, s.Version, a.SHA256)
			}
		}
	}
}
