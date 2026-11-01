// Managed agents: Diffuse installs and tracks the agent CLIs it runs for you.
//
// Diffuse keeps its own copy of each supported agent (Claude Code, Codex) under
// ~/.diffuse/agents/<name>, apart from any copy you installed yourself. The copy has
// a pinned version, is downloaded from the vendor's own release location, and is
// checked against a SHA-256 that ships inside Diffuse, so a release of Diffuse names
// exactly which bytes it will execute. The agent's HOME is the same directory, so its
// sign-in lives there too and never touches your own agent's files or login. The
// directory itself is the caller's (agents.Dir); this file only fills it.

package share

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxDownloadBytes = 1 << 30
	versionMarker    = ".diffuse-version"
)

// Artifact is one downloadable build. Member names the file to extract from a .tar.gz;
// it is empty when the download is the executable itself.
type Artifact struct {
	URL, SHA256, Member string
}

// Executable is where the managed binary lives below dir, whether or not it is
// installed yet.
func (s Spec) Executable(dir string) string { return filepath.Join(dir, "bin", s.Binary) }

// Installed reports the version installed below dir, or "" if the agent is not installed.
func (s Spec) Installed(dir string) string {
	if info, err := os.Stat(s.Executable(dir)); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, versionMarker))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// Complete reports whether everything the agent needs to run is below dir: its
// executable and, for an agent that has one, its helper. An install made before a helper
// was required is Installed but not Complete, and `diffuse update` repairs it.
func (s Spec) Complete(dir string) bool {
	if s.Installed(dir) == "" {
		return false
	}
	if s.Helper == "" {
		return true
	}
	info, err := os.Stat(filepath.Join(dir, "bin", s.Helper))
	return err == nil && info.Mode().IsRegular()
}

// Current reports whether the copy below dir is the version this Diffuse pins and is
// complete.
func (s Spec) Current(dir string) bool {
	return s.Installed(dir) == s.Version && s.Complete(dir)
}

// Supported reports whether a managed build exists for this machine.
func (s Spec) Supported() bool {
	_, ok := s.Artifacts[runtime.GOOS+"/"+runtime.GOARCH]
	return ok
}

// Install downloads the pinned build for this machine (and its helper, if the agent
// needs one), verifies each SHA-256 and places the executable at Executable(dir),
// replacing any older copy. Sign-in state in the directory is left alone, so an update
// does not log you out. onProgress, which may be nil, receives bytes downloaded so far
// and the expected total.
func (s Spec) Install(ctx context.Context, dir string, onProgress func(done, total int64)) error {
	return s.install(ctx, dir, runtime.GOOS+"/"+runtime.GOARCH, onProgress)
}

func (s Spec) install(ctx context.Context, dir, platform string, onProgress func(done, total int64)) error {
	build, ok := s.Artifacts[platform]
	if !ok {
		return fmt.Errorf("there is no managed %s build for %s; install it yourself and set `executable` in the config", s.Label, platform)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		return err
	}
	if s.Helper != "" {
		helper, ok := s.HelperArtifacts[platform]
		if !ok {
			return fmt.Errorf("there is no managed %s helper for %s", s.Label, platform)
		}
		if err := place(ctx, helper, dir, filepath.Join(dir, "bin", s.Helper), onProgress); err != nil {
			return err
		}
	}
	if err := place(ctx, build, dir, s.Executable(dir), onProgress); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, versionMarker), []byte(s.Version+"\n"), 0o600); err != nil {
		return err
	}
	return nil
}

// place downloads a build, verifies it, and moves the executable to target atomically.
func place(ctx context.Context, build Artifact, dir, target string, onProgress func(done, total int64)) error {
	downloaded, err := download(ctx, build, dir, onProgress)
	if err != nil {
		return err
	}
	defer os.Remove(downloaded)
	staged := target + ".new"
	defer os.Remove(staged)
	if build.Member == "" {
		if err := copyFile(downloaded, staged); err != nil {
			return err
		}
	} else if err := extract(downloaded, build.Member, staged); err != nil {
		return err
	}
	if err := os.Chmod(staged, 0o700); err != nil {
		return err
	}
	return os.Rename(staged, target)
}

// download fetches the artifact into dir and returns the temporary file, only after its
// SHA-256 equals the pinned value. Only HTTPS (or literal loopback HTTP, for tests) is
// accepted, including across redirects.
func download(ctx context.Context, build Artifact, dir string, onProgress func(done, total int64)) (string, error) {
	if err := checkURL(build.URL); err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 20 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return checkURL(r.URL.String())
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, build.URL, nil)
	if err != nil {
		return "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed: HTTP %d", response.StatusCode)
	}
	file, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	counted := &counter{total: response.ContentLength, report: onProgress}
	_, copyErr := io.Copy(io.MultiWriter(file, hash, counted), io.LimitReader(response.Body, maxDownloadBytes+1))
	if onProgress != nil && copyErr == nil {
		onProgress(counted.done, counted.total)
	}
	closeErr := file.Close()
	switch {
	case copyErr != nil || closeErr != nil:
		os.Remove(file.Name())
		return "", fmt.Errorf("download failed: %v", errors.Join(copyErr, closeErr))
	case hex.EncodeToString(hash.Sum(nil)) != build.SHA256:
		os.Remove(file.Name())
		return "", errors.New("the download does not match the checksum pinned in this diffuse; refusing to install it")
	}
	return file.Name(), nil
}

// counter reports how many bytes have passed through it.
type counter struct {
	done, total int64
	report      func(done, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.report != nil {
		c.report(c.done, c.total)
	}
	return len(p), nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return errors.New("invalid download URL")
	}
	if u.Scheme == "https" {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && ip != nil && ip.IsLoopback() {
		return nil
	}
	return errors.New("downloads must use HTTPS")
}

// extract writes the named regular file from a .tar.gz to target, and nothing else.
func extract(archive, member, target string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("unreadable archive: %w", err)
	}
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return fmt.Errorf("the archive does not contain %s", member)
		}
		if err != nil {
			return fmt.Errorf("unreadable archive: %w", err)
		}
		if header.Typeflag != tar.TypeReg || strings.TrimPrefix(header.Name, "./") != member {
			continue
		}
		return writeFile(target, io.LimitReader(reader, maxDownloadBytes))
	}
}

func copyFile(from, to string) error {
	file, err := os.Open(from)
	if err != nil {
		return err
	}
	defer file.Close()
	return writeFile(to, file)
}

func writeFile(path string, source io.Reader) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, source); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
