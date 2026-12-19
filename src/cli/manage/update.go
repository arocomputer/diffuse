package manage

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
)

// Release builds set version through the linker's -X flag.
var version string

// Version falls back to Go module build information for source installs.
func Version() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

var executablePath = os.Executable

func update(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	check := flags.Bool("check", false, "report current and latest Diffuse versions without changing anything")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse update [--check]\n\nCheck GitHub for Diffuse releases.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "diffuse update: takes only --check; use --help for usage")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	executable, err := executablePath()
	if err != nil && !*check {
		fmt.Fprintln(stderr, "diffuse update:", err)
		return 1
	}
	ui := term.New(out)
	defer ui.HideCursor()()
	if err := updateDiffuse(ctx, Version(), executable, invokedPath(os.Args[0]), *check, out); err != nil {
		if t := term.New(stderr); t.Interactive() && ui.Interactive() {
			t.Fail("Update failed", "")
			t.Link()
			t.End(term.Text(err.Error()))
		} else {
			fmt.Fprintln(stderr, "diffuse update:", err)
		}
		return 1
	}
	return 0
}

const releaseDownloadLimit = 128 << 20

var releaseTag = regexp.MustCompile(`^v0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type diffuseRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// updateDiffuse replaces only a direct archive installation, never during --check.
func updateDiffuse(ctx context.Context, current, executable, invoked string, check bool, out io.Writer) error {
	base := os.Getenv("DIFFUSE_RELEASE_URL")
	if base == "" {
		base = "https://api.github.com"
	}
	client := &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if r.URL.Scheme != "https" {
			return errors.New("release redirects must use HTTPS")
		}
		return releaseURL(r.URL.String())
	}}
	t := term.New(out)
	t.Begin("Update")
	stop := t.WorkingStep("Checking releases")
	var metadata bytes.Buffer
	status, err := fetchRelease(ctx, client, strings.TrimRight(base, "/")+"/repos/arocomputer/diffuse/releases/latest", &metadata, 1<<20)
	stop()
	if err != nil {
		return err
	}
	if !t.Interactive() {
		fmt.Fprintf(out, "Diffuse current: %s\n", term.Text(current))
	}
	if status == http.StatusNotFound {
		if t.Interactive() {
			t.End("No published releases  " + t.Dim(term.Text(current)))
			return nil
		}
		fmt.Fprintln(out, "Diffuse latest: none (no published release)\nupdate available: no")
		return nil
	}
	var latest diffuseRelease
	if err := json.Unmarshal(metadata.Bytes(), &latest); err != nil {
		return errors.New("invalid release metadata")
	}
	if !releaseTag.MatchString(latest.Tag) || latest.Draft || latest.Prerelease {
		return errors.New("latest release must be a published v0.MINOR.PATCH release")
	}
	versioned := releaseTag.MatchString(current)
	if versioned && compareRelease(current, latest.Tag) >= 0 {
		if t.Interactive() {
			if current != latest.Tag {
				t.Note("Latest release  " + t.Dim(latest.Tag))
			}
			t.End("Up to date  " + t.Code(current))
		} else {
			fmt.Fprintf(out, "Diffuse latest: %s\nupdate available: no (already current or newer; never downgrade)\n", latest.Tag)
		}
		return nil
	}
	if t.Interactive() {
		t.Note(t.Dim(term.Text(current)) + " → " + t.Code(latest.Tag))
	} else {
		fmt.Fprintf(out, "Diffuse latest: %s\n", latest.Tag)
	}
	if !versioned {
		if !t.Interactive() {
			fmt.Fprintln(out, "update available: manual install required (development or unsupported build; it will not be replaced)")
		} else if check {
			t.End(t.Warning("Manual update required") + t.Dim("  Development or unsupported build"))
		}
		if !check {
			manualRelease(out, latest.Tag, "development or unsupported build")
		}
		return nil
	}
	if !t.Interactive() {
		fmt.Fprintln(out, "update available: yes")
	} else if check {
		t.End("Run " + t.Code("diffuse update") + " to install")
	}
	if check {
		return nil
	}
	if reason := manualInstallReason(executable, invoked); reason != "" {
		manualRelease(out, latest.Tag, reason)
		return nil
	}
	archive := fmt.Sprintf("diffuse_%s_%s_%s.tar.gz", latest.Tag, runtime.GOOS, runtime.GOARCH)
	archiveURL, sumsURL := "", ""
	for _, asset := range latest.Assets {
		switch asset.Name {
		case archive:
			if archiveURL != "" {
				return errors.New("duplicate release archive")
			}
			archiveURL = asset.URL
		case "SHA256SUMS":
			if sumsURL != "" {
				return errors.New("duplicate release checksum manifest")
			}
			sumsURL = asset.URL
		}
	}
	if archiveURL == "" || sumsURL == "" {
		return fmt.Errorf("release is missing %s or SHA256SUMS", archive)
	}
	var sums bytes.Buffer
	stop = t.WorkingStep("Fetching checksums")
	status, err = fetchRelease(ctx, client, sumsURL, &sums, 1<<20)
	stop()
	if err != nil {
		return err
	} else if status != http.StatusOK {
		return errors.New("release checksum manifest is missing")
	}
	want, err := releaseChecksum(sums.String(), archive)
	if err != nil {
		return err
	}
	download, err := os.CreateTemp(filepath.Dir(executable), ".diffuse-download-*")
	if err != nil {
		if os.IsPermission(err) || errors.Is(err, syscall.EROFS) {
			manualRelease(out, latest.Tag, "the executable directory is not writable")
			return nil
		}
		return err
	}
	defer os.Remove(download.Name())
	defer download.Close()
	hash := sha256.New()
	stop = t.WorkingStep("Downloading")
	status, err = fetchRelease(ctx, client, archiveURL, io.MultiWriter(download, hash), releaseDownloadLimit)
	stop()
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return errors.New("release archive is missing")
	}
	if hex.EncodeToString(hash.Sum(nil)) != want {
		return errors.New("release archive checksum mismatch; refusing to replace Diffuse")
	}
	if _, err := download.Seek(0, io.SeekStart); err != nil {
		return err
	}
	stop = t.WorkingStep("Installing")
	err = replaceDiffuse(download, executable, strings.TrimSuffix(archive, ".tar.gz")+"/diffuse")
	stop()
	if err != nil {
		if os.IsPermission(err) || errors.Is(err, syscall.EROFS) {
			manualRelease(out, latest.Tag, "the executable directory is not writable")
			return nil
		}
		return err
	}
	if t.Interactive() {
		t.OK("Updated", "")
		t.Link()
		t.End(t.Dim("Checksum verified · signature not verified"))
	} else {
		fmt.Fprintf(out, "Diffuse updated to %s (checksum verified; signature not verified)\n", latest.Tag)
	}
	return nil
}

// compareRelease orders validated tags numerically without machine-integer limits.
func compareRelease(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 1; i < 3; i++ {
		if len(left[i]) < len(right[i]) {
			return -1
		}
		if len(left[i]) > len(right[i]) {
			return 1
		}
		if order := strings.Compare(left[i], right[i]); order != 0 {
			return order
		}
	}
	return 0
}

// releaseURL permits plain HTTP only for literal loopback addresses.
func releaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return errors.New("invalid release URL")
	}
	if u.Scheme == "https" {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && ip != nil && ip.IsLoopback() {
		return nil
	}
	return errors.New("release downloads must use HTTPS")
}

// fetchRelease streams a bounded response, allowing 404 for an absent first release.
func fetchRelease(ctx context.Context, client *http.Client, raw string, out io.Writer, limit int64) (int, error) {
	if err := releaseURL(raw); err != nil {
		return 0, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return 0, err
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("release download failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return response.StatusCode, nil
	}
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, fmt.Errorf("release download failed: HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return 0, errors.New("release download exceeds size limit")
	}
	n, err := io.Copy(out, io.LimitReader(response.Body, limit+1))
	if err != nil {
		return 0, err
	}
	if n > limit {
		return 0, errors.New("release download exceeds size limit")
	}
	return response.StatusCode, nil
}

// releaseChecksum requires exactly one SHA-256 entry for the requested archive.
func releaseChecksum(sums, archive string) (string, error) {
	want := ""
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./") != archive {
			continue
		}
		decoded, err := hex.DecodeString(fields[0])
		if err != nil || len(decoded) != sha256.Size || want != "" {
			return "", errors.New("invalid or duplicate archive checksum")
		}
		want = strings.ToLower(fields[0])
	}
	if want == "" {
		return "", errors.New("release checksum manifest does not cover the archive")
	}
	return want, nil
}

// Linux resolves symlinks in os.Executable. Check argv[0] separately to detect a linked installation.
func invokedPath(arg0 string) string {
	if !strings.Contains(arg0, "/") {
		found, err := exec.LookPath(arg0)
		if err != nil {
			return ""
		}
		arg0 = found
	}
	path, err := filepath.Abs(arg0)
	if err != nil {
		return ""
	}
	return path
}

func manualInstallReason(executable, invoked string) string {
	if version == "" {
		return "this source or go install build must be updated using its original installation method"
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil || resolved != executable || invoked != executable {
		return "the executable is a symlink or its installation cannot be identified safely"
	}
	for _, prefix := range []string{"/usr/bin/", "/usr/sbin/", "/bin/", "/sbin/", "/opt/", "/nix/", "/snap/", "/usr/local/Cellar/", "/usr/local/opt/", "/home/linuxbrew/", "/var/lib/"} {
		if strings.HasPrefix(resolved, prefix) {
			return "this executable is in a system or package-manager directory; use the original installer"
		}
	}
	info, err := os.Stat(filepath.Dir(executable))
	if err != nil || info.Mode().Perm()&0o222 == 0 {
		return "the executable directory is not writable"
	}
	return ""
}

// replaceDiffuse stages the verified binary beside the executable for an atomic rename.
func replaceDiffuse(archive io.Reader, executable, member string) error {
	current, err := os.Stat(executable)
	if err != nil {
		return err
	}
	mode := current.Mode().Perm() | 0o100
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	defer gz.Close()
	reader := tar.NewReader(io.LimitReader(gz, 2*releaseDownloadLimit))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return errors.New("release archive does not contain the Diffuse binary")
		}
		if err != nil {
			return err
		}
		if strings.TrimPrefix(header.Name, "./") != member {
			continue
		}
		if header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > releaseDownloadLimit {
			return errors.New("release binary must be a bounded, nonempty regular file")
		}
		staged, err := os.CreateTemp(filepath.Dir(executable), ".diffuse-new-*")
		if err != nil {
			return err
		}
		defer os.Remove(staged.Name())
		defer staged.Close()
		if _, err := io.Copy(staged, reader); err != nil {
			return err
		}
		if err := staged.Chmod(mode); err != nil {
			return err
		}
		if err := staged.Sync(); err != nil {
			return err
		}
		if err := staged.Close(); err != nil {
			return err
		}
		if err := os.Rename(staged.Name(), executable); err != nil {
			return err
		}
		// The binary is already replaced, so a failure is not wrapped as a permission error.
		dir, err := os.Open(filepath.Dir(executable))
		if err != nil {
			return fmt.Errorf("Diffuse was replaced but its directory could not be synced: %v", err)
		}
		defer dir.Close()
		if err := dir.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
			return fmt.Errorf("Diffuse was replaced but its directory could not be synced: %v", err)
		}
		return nil
	}
}

func manualRelease(out io.Writer, tag, reason string) {
	if t := term.New(out); t.Interactive() {
		t.Warn("Manual update required", term.Text(reason))
		t.Link()
		t.End(t.Code("https://github.com/arocomputer/diffuse/releases/tag/" + tag))
		return
	}
	archive := fmt.Sprintf("diffuse_%s_%s_%s.tar.gz", tag, runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(out, "Manual update: %s.\nFor a package-manager install, use that manager's upgrade command.\n", reason)
	fmt.Fprintf(out, "For go install (into your own bin directory):\n  mkdir -p \"$HOME/.local/bin\"\n  GOBIN=\"$HOME/.local/bin\" go install github.com/arocomputer/diffuse@%s\n", tag)
	fmt.Fprintf(out, "For an archive install (into your own bin directory):\n  mkdir -p \"$HOME/.local/bin\"\n  curl --fail --location --proto '=https' --proto-redir '=https' -O https://github.com/arocomputer/diffuse/releases/download/%s/%s\n  curl --fail --location --proto '=https' --proto-redir '=https' -O https://github.com/arocomputer/diffuse/releases/download/%s/SHA256SUMS\n  grep -E '  (\\./)?%s$' SHA256SUMS | sha256sum --check --strict\n  tar -xzf %s\n  install -m 755 %s/diffuse \"$HOME/.local/bin/diffuse\"\n", tag, archive, tag, regexp.QuoteMeta(archive), archive, strings.TrimSuffix(archive, ".tar.gz"))
	fmt.Fprintln(out, "Then put this directory first on PATH:\n  export PATH=\"$HOME/.local/bin:$PATH\"\nSee docs/contributing/development.md#releasing to verify the release's attestation; the CLI verifies checksums only.")
}
