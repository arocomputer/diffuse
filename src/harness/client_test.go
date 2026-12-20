package harness

import (
	"testing"
	"time"
)

func TestProfileIsExplicitBoundedAndCredentialIndependent(t *testing.T) {
	for _, endpoint := range []string{"http://remote.example/chat", "http://localhost/chat", "https://user:secret@model.example/chat", "https://model.example/chat?key=secret", "https://model.example/chat#fragment", "/chat"} {
		if _, err := New(Config{Endpoint: endpoint, Model: "model"}); err == nil {
			t.Fatal("accepted unsafe endpoint", endpoint)
		}
	}
	for _, config := range []Config{{MaxRequests: -1}, {MaxToolCalls: 513}, {Timeout: time.Nanosecond}, {MaxCompletionTokens: 16385}} {
		config.Endpoint, config.Model = "https://model.example/chat", "model"
		if _, err := New(config); err == nil {
			t.Fatal("accepted invalid limits")
		}
	}
	a, err := New(Config{Endpoint: "http://127.0.0.1:8000/v1/chat/completions", Model: "local"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{Endpoint: a.config.Endpoint, Model: "local", APIKey: "other-key"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Config{Endpoint: a.config.Endpoint, Model: "local", MaxRequests: 2})
	if err != nil {
		t.Fatal(err)
	}
	if a.profile.Digest != b.profile.Digest || a.profile.Digest == c.profile.Digest {
		t.Fatal("profile identity does not distinguish scope from credentials")
	}
	original := instructions
	instructions += "\nBe brief."
	d, err := New(Config{Endpoint: a.config.Endpoint, Model: "local"})
	instructions = original
	if err != nil {
		t.Fatal(err)
	}
	if d.profile.Digest == a.profile.Digest {
		t.Fatal("profile identity ignores the instructions")
	}
}

func TestUnknownProtocolIsRejectedAndDigestsDifferByProtocol(t *testing.T) {
	if _, err := New(Config{Protocol: "grpc", Endpoint: "https://api.example/x", Model: "m"}); err == nil {
		t.Fatal("unknown protocol accepted")
	}
	digests := map[string]bool{}
	for _, protocol := range []string{"", Messages} {
		client, err := New(Config{Protocol: protocol, Endpoint: "https://api.example/x", Model: "m"})
		if err != nil {
			t.Fatal(err)
		}
		digests[client.Profile().Digest] = true
	}
	if len(digests) != 2 {
		t.Fatal("profiles of different protocols must have different identities")
	}
}

func TestBehaviorFollowsCodeNotComments(t *testing.T) {
	base := string(tokens([]byte("package p\n\nvar a = 1\n")))
	if base != string(tokens([]byte("package p\n\n// Note.\nvar  a = 1 // More.\n"))) || base == string(tokens([]byte("package p\n\nvar a = 2\n"))) {
		t.Fatal("digest should change with code alone")
	}
}
