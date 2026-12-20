package config

import (
	"net"
	"net/url"
	"regexp"
	"testing"
)

func TestTheTableIsWellFormed(t *testing.T) {
	keyName := regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	seen := map[string]bool{}
	for _, p := range All() {
		if seen[p.ID] || p.ID == "" || p.Name == "" {
			t.Errorf("%q: duplicate or incomplete entry", p.ID)
		}
		seen[p.ID] = true
		if p.Protocol != "chat" && p.Protocol != "messages" && p.Protocol != "responses" && p.ID != Claude {
			t.Errorf("%s: protocol %q", p.ID, p.Protocol)
		}
		u, err := url.Parse(p.Endpoint)
		secure := err == nil && u.Scheme == "https"
		loopback := err == nil && u.Scheme == "http" && net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback()
		if !secure && !(p.Local && loopback) {
			t.Errorf("%s: endpoint %q must be https, or loopback http for a local server", p.ID, p.Endpoint)
		}
		if (p.Local || p.ID == ChatGPT || p.ID == Claude) == (p.KeyEnv != "") {
			t.Errorf("%s: unexpected key variable for this provider", p.ID)
		}
		if p.KeyEnv != "" && !keyName.MatchString(p.KeyEnv) {
			t.Errorf("%s: key variable %q", p.ID, p.KeyEnv)
		}
		if !p.Local && p.ID != ChatGPT && p.Model == "" {
			t.Errorf("%s: a hosted provider needs a default model", p.ID)
		}
	}
	if anthropic, ok := Find("anthropic"); !ok || anthropic.Protocol != "messages" {
		t.Fatal("anthropic must use the Messages protocol")
	}
	if _, ok := Find("nope"); ok {
		t.Fatal("found a provider that does not exist")
	}
	if Snapshot == "" {
		t.Fatal("the snapshot date is missing")
	}
}

func TestAllReturnsACopy(t *testing.T) {
	first := All()
	first[0].ID = "changed"
	if All()[0].ID == "changed" {
		t.Fatal("All must not expose the table")
	}
}
