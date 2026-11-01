package managed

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
	"regexp"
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

// register adds a fake agent served by a loopback server and removes it afterwards.
func register(t *testing.T, name, member string, body []byte, pinned string) spec {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(server.Close)
	s := spec{Label: "Fake", Version: "1.2.3", Binary: "fake", Artifacts: map[string]artifact{runtime.GOOS + "/" + runtime.GOARCH: {URL: server.URL + "/fake", SHA256: pinned, Member: member}}}
	specs[name] = s
	t.Cleanup(func() { delete(specs, name) })
	return s
}

func TestInstallVerifiesTheChecksumAndPlacesAnExecutable(t *testing.T) {
	binary := []byte("#!/bin/sh\necho hi\n")
	s := register(t, "fake", "", binary, sum(binary))
	var done, total int64
	if err := Install(context.Background(), "fake", func(d, tot int64) { done, total = d, tot }); err != nil {
		t.Fatal(err)
	}
	exe, _ := Executable("fake")
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm() != 0o700 || !Current("fake") || Installed("fake") != s.Version {
		t.Fatalf("exe %v err %v installed %q", info, err, Installed("fake"))
	}
	data, _ := os.ReadFile(exe)
	if !bytes.Equal(data, binary) || done != int64(len(binary)) || total != int64(len(binary)) {
		t.Fatalf("content %q, progress %d/%d", data, done, total)
	}
}

func TestInstallExtractsOnlyTheNamedMemberFromAnArchive(t *testing.T) {
	archive := tarball(t, map[string]string{"README": "docs", "codex-x": "the binary"})
	register(t, "fake", "codex-x", archive, sum(archive))
	if err := Install(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	exe, _ := Executable("fake")
	if data, _ := os.ReadFile(exe); string(data) != "the binary" {
		t.Fatalf("extracted %q", data)
	}
	dir, _ := Dir("fake")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() == "README" {
			t.Fatal("extracted an unrequested member")
		}
	}
	missing := tarball(t, map[string]string{"other": "x"})
	register(t, "fake2", "wanted", missing, sum(missing))
	if err := Install(context.Background(), "fake2", nil); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("a missing member must fail: %v", err)
	}
}

func TestInstallRefusesABuildThatDoesNotMatchThePinnedChecksum(t *testing.T) {
	register(t, "fake", "", []byte("tampered"), sum([]byte("expected")))
	err := Install(context.Background(), "fake", nil)
	exe, _ := Executable("fake")
	if err == nil || !strings.Contains(err.Error(), "checksum") || Installed("fake") != "" {
		t.Fatalf("err %v installed %q", err, Installed("fake"))
	}
	if _, statErr := os.Stat(exe); statErr == nil {
		t.Fatal("a mismatching download was installed")
	}
	dir, _ := Dir("fake")
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".download-*")); len(leftovers) != 0 {
		t.Fatalf("temporary download left behind: %v", leftovers)
	}
}

func TestUpdateReplacesAnOlderCopyAndKeepsTheSignInState(t *testing.T) {
	v1 := []byte("v1")
	s := register(t, "fake", "", v1, sum(v1))
	if err := Install(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	dir, _ := Dir("fake")
	login := filepath.Join(dir, ".fake", "credentials")
	os.MkdirAll(filepath.Dir(login), 0o700)
	os.WriteFile(login, []byte("token"), 0o600)
	v2 := []byte("v2")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(v2) }))
	t.Cleanup(server.Close)
	s.Version = "2.0.0"
	s.Artifacts = map[string]artifact{runtime.GOOS + "/" + runtime.GOARCH: {URL: server.URL, SHA256: sum(v2)}}
	specs["fake"] = s
	if Current("fake") {
		t.Fatal("an older copy must not count as current")
	}
	if err := Install(context.Background(), "fake", nil); err != nil || !Current("fake") {
		t.Fatalf("update: %v", err)
	}
	if kept, _ := os.ReadFile(login); string(kept) != "token" {
		t.Fatal("an update removed the agent's sign-in")
	}
}

func TestUnsupportedPlatformsAndInsecureURLsAreRefused(t *testing.T) {
	register(t, "fake", "", []byte("x"), sum([]byte("x")))
	if err := install(context.Background(), "fake", specs["fake"], "plan9/mips", nil); err == nil || !strings.Contains(err.Error(), "no managed") {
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

func TestPinnedBuildsAreWellFormed(t *testing.T) {
	hex64 := regexp.MustCompile(`^[a-f0-9]{64}$`)
	for name, s := range specs {
		if s.Version == "" || s.Label == "" || s.Binary == "" || len(s.Artifacts) < 4 {
			t.Errorf("%s: incomplete spec", name)
		}
		if (s.Helper == "") != (len(s.HelperArtifacts) == 0) || (s.Helper != "" && len(s.HelperArtifacts) != len(s.Artifacts)) {
			t.Errorf("%s: a helper needs a build for every platform the agent has", name)
		}
		all := map[string]artifact{}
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

func TestAnAgentWithAHelperInstallsBothAndIsIncompleteWithoutIt(t *testing.T) {
	main, helper := []byte("#!/bin/sh\necho main\n"), []byte("#!/bin/sh\necho helper\n")
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/helper" {
			w.Write(helper)
			return
		}
		w.Write(main)
	}))
	t.Cleanup(server.Close)
	platform := runtime.GOOS + "/" + runtime.GOARCH
	specs["fake"] = spec{Label: "Fake", Version: "1.2.3", Binary: "fake", Helper: "fake-helper",
		Artifacts:       map[string]artifact{platform: {URL: server.URL + "/main", SHA256: sum(main)}},
		HelperArtifacts: map[string]artifact{platform: {URL: server.URL + "/helper", SHA256: sum(helper)}}}
	t.Cleanup(func() { delete(specs, "fake") })
	if err := Install(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	exe, _ := Executable("fake")
	beside, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "fake-helper"))
	if err != nil || !bytes.Equal(beside, helper) || !Current("fake") {
		t.Fatalf("the helper must sit beside the agent: %q %v", beside, err)
	}
	// An install from before the helper existed is still seen (so `update` repairs it)
	// but is not complete, so a review refuses it instead of running an agent that
	// cannot read files.
	os.Remove(filepath.Join(filepath.Dir(exe), "fake-helper"))
	if Installed("fake") == "" || Complete("fake") || Current("fake") {
		t.Fatal("an agent missing its helper must be installed but neither complete nor current")
	}
	if err := Install(context.Background(), "fake", nil); err != nil || !Complete("fake") || !Current("fake") {
		t.Fatalf("installing again must repair it: %v", err)
	}
}
