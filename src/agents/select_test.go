package agents

import (
	"testing"

	"github.com/arocomputer/diffuse/src/store"
)

func TestNeedsKeyFollowsTheProviderTableAndLoopbackForCustom(t *testing.T) {
	for _, preset := range store.All() {
		resolved, err := (store.Settings{Kind: "diffuse", Provider: preset.ID, Model: "m"}).Resolve()
		if err != nil {
			t.Fatalf("%s: %v", preset.ID, err)
		}
		if NeedsKey(resolved) == preset.Local {
			t.Errorf("%s: hosted providers need a key, local servers do not", preset.ID)
		}
	}
	for endpoint, want := range map[string]bool{"http://127.0.0.1:8000/v1/chat/completions": false, "http://[::1]:8000/v1/chat/completions": false, "https://gateway.example/v1/chat/completions": true} {
		if got := NeedsKey(store.Settings{Kind: "diffuse", Provider: store.Custom, Endpoint: endpoint, Model: "m"}); got != want {
			t.Errorf("custom %s: NeedsKey %v, want %v", endpoint, got, want)
		}
	}
}
