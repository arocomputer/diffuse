// Managed agents: Diffuse installs and tracks the agent CLIs it runs for you.
//
// Diffuse keeps its own copy of each supported agent (Claude Code, Codex) under
// ~/.diffuse/agents/<name>, apart from any copy you installed yourself. The copy has
// a pinned version, is downloaded from the vendor's own release location, and is
// checked against a SHA-256 that ships inside Diffuse, so a release of Diffuse names
// exactly which bytes it will execute. The agent's HOME is the same directory, so its
// sign-in lives there too and never touches your own agent's files or login.

package agents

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
	"sort"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/store"
)

const (
	maxDownloadBytes = 1 << 30
	versionMarker    = ".diffuse-version"
)

// artifact is one downloadable build. Member names the file to extract from a .tar.gz;
// it is empty when the download is the executable itself.
type artifact struct {
	URL, SHA256, Member string
}

// spec describes one managed agent. Artifacts are keyed by GOOS/GOARCH. Helper, if set,
// is a second executable the agent expects beside its own (Codex's code-mode host,
// without which it cannot read a file); HelperArtifacts are its builds.
type spec struct {
	Label           string
	Version         string
	Binary          string
	Artifacts       map[string]artifact
	Helper          string
	HelperArtifacts map[string]artifact
}

// specs holds the pinned agents. To bump one, change Version, the URLs and every
// SHA-256 together (see docs/development.md); a test checks they are well formed.
var specs = map[string]spec{
	"claude": {
		Label: "Claude Code", Version: "2.1.314", Binary: "claude",
		Artifacts: map[string]artifact{
			"linux/amd64":  {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/linux-x64/claude", SHA256: "4487042b4c4f5d88d4568f68ae98aae0b1ffae58864cf57fb868641bc5f84594"},
			"linux/arm64":  {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/linux-arm64/claude", SHA256: "a66c0a8f5d0c87a439953d797985192bbcbaefbce2e0d7b2eaa8df30ef0f3ef2"},
			"darwin/amd64": {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/darwin-x64/claude", SHA256: "404779a308a358ecec8b25c8bccf0ce79a94cf261d12cb74065518d189c174f8"},
			"darwin/arm64": {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/darwin-arm64/claude", SHA256: "21d6e7b9a6f07b4cfcb7df13760b3b72aa25e084e13a5354413382987ba832ed"},
		},
	},
	"codex": {
		Label: "Codex", Version: "0.166.0", Binary: "codex", Helper: "codex-code-mode-host",
		Artifacts: map[string]artifact{
			"linux/amd64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-x86_64-unknown-linux-musl.tar.gz", SHA256: "a0bf572d2f93f056c6712a6da348e96078dc84f3885fd7be67807ef389cb3978", Member: "codex-x86_64-unknown-linux-musl"},
			"linux/arm64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-aarch64-unknown-linux-musl.tar.gz", SHA256: "94eb707605ec2646b2e05b7edf7c4e7b3ccf02b16237c34ae9beb8cfb7f810a9", Member: "codex-aarch64-unknown-linux-musl"},
			"darwin/amd64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-x86_64-apple-darwin.tar.gz", SHA256: "db0c38713c36199b12e7c8d1629386c35a4ce8f99e1c9ce72f1725a74df67b57", Member: "codex-x86_64-apple-darwin"},
			"darwin/arm64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-aarch64-apple-darwin.tar.gz", SHA256: "c48824462fc57681eafb0925d97b11b589010475613904f570b42fea53e240d5", Member: "codex-aarch64-apple-darwin"},
		},
		HelperArtifacts: map[string]artifact{
			"linux/amd64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-x86_64-unknown-linux-musl.tar.gz", SHA256: "7588334fd47bc4003d970b70dfd4d1e4578491b1e9baa72976a4c2d7e97590da", Member: "codex-code-mode-host-x86_64-unknown-linux-musl"},
			"linux/arm64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-aarch64-unknown-linux-musl.tar.gz", SHA256: "ac98d1f878e353a16cba711fd47bfef2f6c814109bdd819ee2b6b6d6a19701e7", Member: "codex-code-mode-host-aarch64-unknown-linux-musl"},
			"darwin/amd64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-x86_64-apple-darwin.tar.gz", SHA256: "b35c775d5e5f8d60d05e0de7154e5bbbf320b6d0e28a3237d42cc8a742ccaf65", Member: "codex-code-mode-host-x86_64-apple-darwin"},
			"darwin/arm64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-aarch64-apple-darwin.tar.gz", SHA256: "7abd50fe5f033495a7b693c45fb82dc57093a18f1c4ba3e8043577de46c5c7c5", Member: "codex-code-mode-host-aarch64-apple-darwin"},
		},
	},
}

// Names lists the managed agents, sorted.
func Names() []string {
	names := make([]string, 0, len(specs))
	for name := range specs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Known reports whether name is a managed agent.
func Known(name string) bool { _, ok := specs[name]; return ok }

// Label is the agent's display name, such as "Claude Code".
func Label(name string) string { return specs[name].Label }

// Version is the version this Diffuse is pinned to.
func Version(name string) string { return specs[name].Version }

// Dir is the agent's private directory, which is also its HOME.
func Dir(name string) (string, error) {
	if !Known(name) {
		return "", fmt.Errorf("unknown agent %q", name)
	}
	base, err := store.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "agents", name), nil
}

// Executable is where the managed binary lives, whether or not it is installed yet.
func Executable(name string) (string, error) {
	dir, err := Dir(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "bin", specs[name].Binary), nil
}

// Installed reports the installed version, or "" if the agent is not installed.
func Installed(name string) string {
	dir, err := Dir(name)
	if err != nil {
		return ""
	}
	exe, _ := Executable(name)
	if info, err := os.Stat(exe); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, versionMarker))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// Complete reports whether everything the agent needs to run is on disk: its executable
// and, for an agent that has one, its helper. An install made before a helper was
// required is Installed but not Complete, and `diffuse update` repairs it.
func Complete(name string) bool {
	dir, err := Dir(name)
	if err != nil || Installed(name) == "" {
		return false
	}
	helper := specs[name].Helper
	if helper == "" {
		return true
	}
	info, err := os.Stat(filepath.Join(dir, "bin", helper))
	return err == nil && info.Mode().IsRegular()
}

// Current reports whether the installed copy is the version this Diffuse pins and is
// complete.
func Current(name string) bool {
	return Known(name) && Installed(name) == specs[name].Version && Complete(name)
}

// Supported reports whether a managed build exists for this machine.
func Supported(name string) bool {
	_, ok := specs[name].Artifacts[runtime.GOOS+"/"+runtime.GOARCH]
	return ok
}

// Install downloads the pinned build for this machine (and its helper, if the agent
// needs one), verifies each SHA-256 and places the executable at Executable(name),
// replacing any older copy. Sign-in state in the agent's
// directory is left alone, so an update does not log you out. onProgress, which may be
// nil, receives bytes downloaded so far and the expected total.
func Install(ctx context.Context, name string, onProgress func(done, total int64)) error {
	return install(ctx, name, specs[name], runtime.GOOS+"/"+runtime.GOARCH, onProgress)
}

func install(ctx context.Context, name string, s spec, platform string, onProgress func(done, total int64)) error {
	build, ok := s.Artifacts[platform]
	if !ok {
		return fmt.Errorf("there is no managed %s build for %s; install it yourself and set `executable` in the config", s.Label, platform)
	}
	dir, err := Dir(name)
	if err != nil {
		return err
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
	if err := place(ctx, build, dir, filepath.Join(dir, "bin", s.Binary), onProgress); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, versionMarker), []byte(s.Version+"\n"), 0o600); err != nil {
		return err
	}
	return nil
}

// place downloads a build, verifies it, and moves the executable to target atomically.
func place(ctx context.Context, build artifact, dir, target string, onProgress func(done, total int64)) error {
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
func download(ctx context.Context, build artifact, dir string, onProgress func(done, total int64)) (string, error) {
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
