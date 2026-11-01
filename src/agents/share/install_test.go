package share

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sum(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(gz)
	for name, content := range files {
		if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		archive.Write([]byte(content))
	}
	archive.Close()
	gz.Close()
	return buffer.Bytes()
}

// register serves a fake agent from a loopback server and returns its spec with an
// empty directory to install it in.
func register(t *testing.T, member string, body []byte, pinned string) (Spec, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(server.Close)
	s := Spec{Label: "Fake", Version: "1.2.3", Binary: "fake", Artifacts: map[string]Artifact{runtime.GOOS + "/" + runtime.GOARCH: {URL: server.URL + "/fake", SHA256: pinned, Member: member}}}
	return s, t.TempDir()
}

func TestInstallVerifiesTheChecksumAndPlacesAnExecutable(t *testing.T) {
	binary := []byte("#!/bin/sh\necho hi\n")
	s, dir := register(t, "", binary, sum(binary))
	var done, total int64
	if err := s.Install(context.Background(), dir, func(d, tot int64) { done, total = d, tot }); err != nil {
		t.Fatal(err)
	}
	exe := s.Executable(dir)
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm() != 0o700 || !s.Current(dir) || s.Installed(dir) != s.Version {
		t.Fatalf("exe %v err %v installed %q", info, err, s.Installed(dir))
	}
	data, _ := os.ReadFile(exe)
	if !bytes.Equal(data, binary) || done != int64(len(binary)) || total != int64(len(binary)) {
		t.Fatalf("content %q, progress %d/%d", data, done, total)
	}
}

func TestInstallExtractsOnlyTheNamedMemberFromAnArchive(t *testing.T) {
	archive := tarball(t, map[string]string{"README": "docs", "codex-x": "the binary"})
	s, dir := register(t, "codex-x", archive, sum(archive))
	if err := s.Install(context.Background(), dir, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(s.Executable(dir)); string(data) != "the binary" {
		t.Fatalf("extracted %q", data)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() == "README" {
			t.Fatal("extracted an unrequested member")
		}
	}
	missing := tarball(t, map[string]string{"other": "x"})
	s, dir = register(t, "wanted", missing, sum(missing))
	if err := s.Install(context.Background(), dir, nil); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("a missing member must fail: %v", err)
	}
}

func TestInstallRefusesABuildThatDoesNotMatchThePinnedChecksum(t *testing.T) {
	s, dir := register(t, "", []byte("tampered"), sum([]byte("expected")))
	err := s.Install(context.Background(), dir, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum") || s.Installed(dir) != "" {
		t.Fatalf("err %v installed %q", err, s.Installed(dir))
	}
	if _, statErr := os.Stat(s.Executable(dir)); statErr == nil {
		t.Fatal("a mismatching download was installed")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".download-*")); len(leftovers) != 0 {
		t.Fatalf("temporary download left behind: %v", leftovers)
	}
}

func TestUpdateReplacesAnOlderCopyAndKeepsTheSignInState(t *testing.T) {
	v1 := []byte("v1")
	s, dir := register(t, "", v1, sum(v1))
	if err := s.Install(context.Background(), dir, nil); err != nil {
		t.Fatal(err)
	}
	login := filepath.Join(dir, ".fake", "credentials")
	os.MkdirAll(filepath.Dir(login), 0o700)
	os.WriteFile(login, []byte("token"), 0o600)
	v2 := []byte("v2")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(v2) }))
	t.Cleanup(server.Close)
	s.Version = "2.0.0"
	s.Artifacts = map[string]Artifact{runtime.GOOS + "/" + runtime.GOARCH: {URL: server.URL, SHA256: sum(v2)}}
	if s.Current(dir) {
		t.Fatal("an older copy must not count as current")
	}
	if err := s.Install(context.Background(), dir, nil); err != nil || !s.Current(dir) {
		t.Fatalf("update: %v", err)
	}
	if kept, _ := os.ReadFile(login); string(kept) != "token" {
		t.Fatal("an update removed the agent's sign-in")
	}
}

func TestUnsupportedPlatformsAndInsecureURLsAreRefused(t *testing.T) {
	s, dir := register(t, "", []byte("x"), sum([]byte("x")))
	if err := s.install(context.Background(), dir, "plan9/mips", nil); err == nil || !strings.Contains(err.Error(), "no managed") {
		t.Fatalf("unsupported platform: %v", err)
	}
	for _, bad := range []string{"http://example.com/x", "ftp://example.com/x", "https://user:pass@example.com/x", "https:///x"} {
		if checkURL(bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if checkURL("https://example.com/x") != nil || checkURL("http://127.0.0.1:9/x") != nil {
		t.Error("https and loopback http must be accepted")
	}
}

func TestAnAgentWithAHelperInstallsBothAndIsIncompleteWithoutIt(t *testing.T) {
	main, helper := []byte("#!/bin/sh\necho main\n"), []byte("#!/bin/sh\necho helper\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/helper" {
			w.Write(helper)
			return
		}
		w.Write(main)
	}))
	t.Cleanup(server.Close)
	platform := runtime.GOOS + "/" + runtime.GOARCH
	s := Spec{Label: "Fake", Version: "1.2.3", Binary: "fake", Helper: "fake-helper",
		Artifacts:       map[string]Artifact{platform: {URL: server.URL + "/main", SHA256: sum(main)}},
		HelperArtifacts: map[string]Artifact{platform: {URL: server.URL + "/helper", SHA256: sum(helper)}}}
	dir := t.TempDir()
	if err := s.Install(context.Background(), dir, nil); err != nil {
		t.Fatal(err)
	}
	exe := s.Executable(dir)
	beside, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "fake-helper"))
	if err != nil || !bytes.Equal(beside, helper) || !s.Current(dir) {
		t.Fatalf("the helper must sit beside the agent: %q %v", beside, err)
	}
	// An install from before the helper existed is still seen (so `update` repairs it)
	// but is not complete, so a review refuses it instead of running an agent that
	// cannot read files.
	os.Remove(filepath.Join(filepath.Dir(exe), "fake-helper"))
	if s.Installed(dir) == "" || s.Complete(dir) || s.Current(dir) {
		t.Fatal("an agent missing its helper must be installed but neither complete nor current")
	}
	if err := s.Install(context.Background(), dir, nil); err != nil || !s.Complete(dir) || !s.Current(dir) {
		t.Fatalf("installing again must repair it: %v", err)
	}
}
