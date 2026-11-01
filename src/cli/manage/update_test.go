package manage

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/store/config"
)

func TestUpdateReportsEachManagedAgentWithoutInstallingUnrequestedOnes(t *testing.T) {
	isolatedHome(t)
	fakeDiffuseRelease(t, "v0.1.0", false)
	code, out, _ := invoke(t, "update")
	if code != 0 || !strings.Contains(out, "Claude Code  not installed") || !strings.Contains(out, "Codex  not installed") || !strings.Contains(out, "already current") {
		t.Fatalf("update: %d %s", code, out)
	}
	if code, _, _ := invoke(t, "update", "now"); code != 2 {
		t.Fatalf("update takes no arguments, exit %d", code)
	}
}

func TestUpdateRepairsAnAgentThatLostItsHelper(t *testing.T) {
	isolatedHome(t)
	dir, _ := agents.Dir("codex")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "bin", "codex"), []byte("x"), 0o700)
	os.WriteFile(filepath.Join(dir, ".diffuse-version"), []byte(agents.Version("codex")+"\n"), 0o600)
	saveSettings(t, config.Settings{Kind: "codex"})
	if code, out, _ := invoke(t, "doctor"); code != 1 || !strings.Contains(out, "missing a file it needs; run 'diffuse update'") {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, _, err := agents.Open(); err == nil || !strings.Contains(err.Error(), "diffuse update") {
		t.Fatalf("a review must refuse an incomplete agent: %v", err)
	}
	// update repairs only what it can see, so the agent must still read as installed.
	if agents.Installed("codex") == "" || agents.Current("codex") {
		t.Fatalf("an incomplete agent must be installed but not current, or update would skip it")
	}
}

// fakeDiffuseRelease serves one complete release over loopback and returns a
// disposable installed binary plus an asset request counter. No real API is used.
// The binary's directory is symlink-free, as macOS temporary directories are not.
func fakeDiffuseRelease(t *testing.T, tag string, mismatch bool) (string, *atomic.Int32) {
	t.Helper()
	previous := version
	version = "v0.1.0"
	t.Cleanup(func() { version = previous })
	target := filepath.Join(resolvedTempDir(t), "diffuse")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("diffuse_%s_%s_%s", tag, runtime.GOOS, runtime.GOARCH)
	archive := releaseArchive(t, name+"/diffuse", tar.TypeReg, "new binary")
	hash := sha256.Sum256(archive)
	if mismatch {
		hash = sha256.Sum256([]byte("wrong archive"))
	}
	var assets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host + "/releases/download/" + tag + "/"
		switch r.URL.Path {
		case "/repos/arocomputer/diffuse/releases/latest":
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": tag,
				"assets": []map[string]string{
					{"name": name + ".tar.gz", "browser_download_url": base + name + ".tar.gz"},
					{"name": "SHA256SUMS", "browser_download_url": base + "SHA256SUMS"},
				},
			})
		case "/releases/download/" + tag + "/SHA256SUMS":
			assets.Add(1)
			fmt.Fprintf(w, "%x  %s.tar.gz\n", hash, name)
		case "/releases/download/" + tag + "/" + name + ".tar.gz":
			assets.Add(1)
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("DIFFUSE_RELEASE_URL", server.URL)
	return target, &assets
}

// resolvedTempDir is a temporary directory named without symlinks.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// releaseArchive makes a tarball whose sole member can exercise extraction limits.
func releaseArchive(t *testing.T, member string, kind byte, content string) []byte {
	t.Helper()
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tarball := tar.NewWriter(gz)
	header := &tar.Header{Name: member, Typeflag: kind, Mode: 0o755}
	if kind == tar.TypeReg {
		header.Size = int64(len(content))
	}
	if err := tarball.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if kind == tar.TypeReg {
		if _, err := io.WriteString(tarball, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

// TestUpdateDiffuseNewerReplacesAtomically checks content, kept mode and staging cleanup.
func TestUpdateDiffuseNewerReplacesAtomically(t *testing.T) {
	target, assets := fakeDiffuseRelease(t, "v0.2.0", false)
	if err := os.Chmod(target, 0o750); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(target)
	var out bytes.Buffer
	if err := updateDiffuse(context.Background(), "v0.1.0", target, target, false, &out); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(target)
	data, _ := os.ReadFile(target)
	entries, _ := os.ReadDir(filepath.Dir(target))
	if err != nil || string(data) != "new binary" || os.SameFile(before, after) || after.Mode().Perm() != 0o750 || len(entries) != 1 || assets.Load() != 2 || !strings.Contains(out.String(), "diffuse updated to v0.2.0") {
		t.Fatalf("update: %s, %v, %s", data, err, out.String())
	}
}

// TestUpdateDiffuseNeverDowngrades includes a minor version's numeric boundary.
func TestUpdateDiffuseNeverDowngrades(t *testing.T) {
	for _, current := range []string{"v0.2.0", "v0.10.0"} {
		t.Run(current, func(t *testing.T) {
			target, assets := fakeDiffuseRelease(t, "v0.2.0", false)
			var out bytes.Buffer
			if err := updateDiffuse(context.Background(), current, target, target, false, &out); err != nil || assets.Load() != 0 || !strings.Contains(out.String(), "update available: no") {
				t.Fatalf("current version: %v, %s", err, out.String())
			}
		})
	}
}

// TestUpdateDiffuseRejectsNonReleaseTags keeps the updater on the v0 release channel.
func TestUpdateDiffuseRejectsNonReleaseTags(t *testing.T) {
	for _, tag := range []string{"v1.0.0", "v0.2.0-rc.1", "v0.02.0"} {
		t.Run(tag, func(t *testing.T) {
			target, assets := fakeDiffuseRelease(t, tag, false)
			err := updateDiffuse(context.Background(), "v0.1.0", target, target, false, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "v0.MINOR.PATCH") || assets.Load() != 0 {
				t.Fatalf("unsupported release: %v", err)
			}
		})
	}
}

// TestUpdateDiffuseMismatchLeavesBinaryUntouched pins the integrity boundary.
func TestUpdateDiffuseMismatchLeavesBinaryUntouched(t *testing.T) {
	target, _ := fakeDiffuseRelease(t, "v0.2.0", true)
	err := updateDiffuse(context.Background(), "v0.1.0", target, target, false, io.Discard)
	data, _ := os.ReadFile(target)
	entries, _ := os.ReadDir(filepath.Dir(target))
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") || string(data) != "old binary" || len(entries) != 1 {
		t.Fatalf("mismatch: %v; binary %s; staging files %v", err, data, entries)
	}
}

// TestUpdateDiffuseUnwritableDirectoryPrintsManualSteps also works as root.
func TestUpdateDiffuseUnwritableDirectoryPrintsManualSteps(t *testing.T) {
	target, assets := fakeDiffuseRelease(t, "v0.2.0", false)
	dir := filepath.Dir(target)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	var out bytes.Buffer
	if err := updateDiffuse(context.Background(), "v0.1.0", target, target, false, &out); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "old binary" || assets.Load() != 0 || !strings.Contains(out.String(), "not writable") || !strings.Contains(out.String(), "sha256sum --check --strict") || !strings.Contains(out.String(), "install -m 755") {
		t.Fatalf("manual fallback: %s", out.String())
	}
}

// TestUpdateCheckSkipsBinaryAndAgentChanges exercises the public command path
// against a replaceable binary that --check must leave alone.
func TestUpdateCheckSkipsBinaryAndAgentChanges(t *testing.T) {
	dir := isolatedHome(t)
	target, assets := fakeDiffuseRelease(t, "v0.2.0", false)
	previous := executablePath
	arguments := os.Args
	executablePath = func() (string, error) { return target, nil }
	os.Args = append([]string{target}, os.Args[1:]...)
	t.Cleanup(func() { executablePath, os.Args = previous, arguments })
	code, out, diagnostic := invoke(t, "update", "--check")
	data, _ := os.ReadFile(target)
	entries, _ := os.ReadDir(dir)
	if code != 0 || diagnostic != "" || string(data) != "old binary" || assets.Load() != 0 || len(entries) != 0 || !strings.Contains(out, "diffuse current: v0.1.0") || !strings.Contains(out, "diffuse latest: v0.2.0") || !strings.Contains(out, "update available: yes") || strings.Contains(out, "Claude Code") {
		t.Fatalf("--check: %d %s %s", code, out, diagnostic)
	}
}

// TestUpdateDiffuseDevelopmentAndGoInstallsRemainManual protects local builds.
func TestUpdateDiffuseDevelopmentAndGoInstallsRemainManual(t *testing.T) {
	for _, current := range []string{"dev", "v0.1.0"} {
		t.Run(current, func(t *testing.T) {
			target, assets := fakeDiffuseRelease(t, "v0.2.0", false)
			version = ""
			var out bytes.Buffer
			if err := updateDiffuse(context.Background(), current, target, target, false, &out); err != nil || assets.Load() != 0 || !strings.Contains(out.String(), "Manual update:") || !strings.Contains(out.String(), "go install github.com/arocomputer/diffuse/src/cli@v0.2.0") {
				t.Fatalf("source build: %v, %s", err, out.String())
			}
		})
	}
}

// TestUpdateDiffuseSymlinkInstallIsManual avoids bypassing package-manager ownership
// when diffuse is run from PATH through a linked binary or a linked directory, while
// the executable is the resolved target, as os.Executable reports it on Linux.
func TestUpdateDiffuseSymlinkInstallIsManual(t *testing.T) {
	for _, linkDirectory := range []bool{false, true} {
		t.Run(fmt.Sprint("directory=", linkDirectory), func(t *testing.T) {
			target, assets := fakeDiffuseRelease(t, "v0.2.0", false)
			bin := filepath.Join(resolvedTempDir(t), "bin")
			link, linked := filepath.Join(bin, "diffuse"), target
			if linkDirectory {
				link, linked = bin, filepath.Dir(target)
			} else if err := os.Mkdir(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(linked, link); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			var out bytes.Buffer
			err := updateDiffuse(context.Background(), "v0.1.0", target, invokedPath("diffuse"), false, &out)
			data, _ := os.ReadFile(target)
			if err != nil || assets.Load() != 0 || string(data) != "old binary" || !strings.Contains(out.String(), "symlink") {
				t.Fatalf("package-manager link: %v, %s", err, out.String())
			}
		})
	}
}

// TestUpdateDiffuseRefusesHTTPRedirect proves rejection before any remote contact.
func TestUpdateDiffuseRefusesHTTPRedirect(t *testing.T) {
	var reached atomic.Bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
	}))
	t.Cleanup(destination.Close)
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusFound)
	}))
	t.Cleanup(source.Close)
	// Trust only the local TLS fake; production still uses the normal root config.
	previous := http.DefaultTransport
	http.DefaultTransport = source.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = previous })
	t.Setenv("DIFFUSE_RELEASE_URL", source.URL)
	err := updateDiffuse(context.Background(), "v0.1.0", "", "", true, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "redirects must use HTTPS") || reached.Load() {
		t.Fatalf("unsafe redirect: %v; reached %v", err, reached.Load())
	}
}

// TestReleaseFetchBoundsChunkedResponses enforces the bound without Content-Length.
func TestReleaseFetchBoundsChunkedResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		io.WriteString(w, strings.Repeat("x", 33))
	}))
	defer server.Close()
	_, err := fetchRelease(context.Background(), server.Client(), server.URL, io.Discard, 32)
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("unbounded response: %v", err)
	}
}

// TestReleaseRejectsUnsafeMembers leaves the old binary for missing files and links.
func TestReleaseRejectsUnsafeMembers(t *testing.T) {
	for _, test := range []struct {
		name string
		kind byte
	}{{"../../diffuse", tar.TypeReg}, {"release/diffuse", tar.TypeSymlink}} {
		t.Run(test.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "diffuse")
			os.WriteFile(target, []byte("old binary"), 0o755)
			archive := releaseArchive(t, test.name, test.kind, "new binary")
			err := replaceDiffuse(bytes.NewReader(archive), target, "release/diffuse")
			data, _ := os.ReadFile(target)
			if err == nil || string(data) != "old binary" {
				t.Fatalf("unsafe member: %v, %s", err, data)
			}
		})
	}
}

// TestUpdateDiffuseNoPublishedReleaseIsSuccessful supports the pre-release period.
func TestUpdateDiffuseNoPublishedReleaseIsSuccessful(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	t.Setenv("DIFFUSE_RELEASE_URL", server.URL)
	var out bytes.Buffer
	if err := updateDiffuse(context.Background(), "dev", "", "", true, &out); err != nil || !strings.Contains(out.String(), "no published release") {
		t.Fatalf("no release: %v, %s", err, out.String())
	}
}
