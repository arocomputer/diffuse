package managed

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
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
	var progress strings.Builder
	if err := Install(context.Background(), "fake", &progress); err != nil {
		t.Fatal(err)
	}
	exe, _ := Executable("fake")
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm() != 0o700 || !Current("fake") || Installed("fake") != s.Version {
		t.Fatalf("exe %v err %v installed %q", info, err, Installed("fake"))
	}
	data, _ := os.ReadFile(exe)
	if !bytes.Equal(data, binary) || !strings.Contains(progress.String(), "checksum verified") {
		t.Fatalf("content %q, progress %q", data, progress.String())
	}
}

func TestInstallExtractsOnlyTheNamedMemberFromAnArchive(t *testing.T) {
	archive := tarball(t, map[string]string{"README": "docs", "codex-x": "the binary"})
	register(t, "fake", "codex-x", archive, sum(archive))
	if err := Install(context.Background(), "fake", io.Discard); err != nil {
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
	if err := Install(context.Background(), "fake2", io.Discard); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("a missing member must fail: %v", err)
	}
}

func TestInstallRefusesABuildThatDoesNotMatchThePinnedChecksum(t *testing.T) {
	register(t, "fake", "", []byte("tampered"), sum([]byte("expected")))
	err := Install(context.Background(), "fake", io.Discard)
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
	if err := Install(context.Background(), "fake", io.Discard); err != nil {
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
	if err := Install(context.Background(), "fake", io.Discard); err != nil || !Current("fake") {
		t.Fatalf("update: %v", err)
	}
	if kept, _ := os.ReadFile(login); string(kept) != "token" {
		t.Fatal("an update removed the agent's sign-in")
	}
}

func TestUnsupportedPlatformsAndInsecureURLsAreRefused(t *testing.T) {
	register(t, "fake", "", []byte("x"), sum([]byte("x")))
	if err := install(context.Background(), "fake", specs["fake"], "plan9/mips", io.Discard); err == nil || !strings.Contains(err.Error(), "no managed") {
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
		for platform, a := range s.Artifacts {
			if !strings.HasPrefix(a.URL, "https://") || !hex64.MatchString(a.SHA256) || !strings.Contains(a.URL, s.Version) {
				t.Errorf("%s %s: URL %q must be https and name version %s; sha %q", name, platform, a.URL, s.Version, a.SHA256)
			}
		}
	}
}
