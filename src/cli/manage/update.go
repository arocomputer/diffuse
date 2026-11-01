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

	"github.com/arocomputer/diffuse/src/agents"
	"github.com/arocomputer/diffuse/src/cli/term"
)

// version is stamped at release time with
// -ldflags "-X github.com/arocomputer/diffuse/src/cli/manage.version=v0.1.0"; the
// updater replaces only a stamped build.
var version string

// Version reports the stamped release, else the module version a
// `go install pkg@version` build records, else "dev" for a local build.
func Version() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// executablePath finds the running binary; tests point it at a disposable file.
var executablePath = os.Executable

// update explicitly checks GitHub for Diffuse releases and updates installed
// agents to this build's pins. --check only reports Diffuse versions and writes nothing.
func update(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	check := flags.Bool("check", false, "report current and latest diffuse versions without changing anything")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: diffuse update [--check]\n\nCheck GitHub for diffuse releases and update installed agents to this build's pins.")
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
	failed := false
	if err := updateDiffuse(ctx, Version(), executable, invokedPath(os.Args[0]), *check, out); err != nil {
		fmt.Fprintln(stderr, "diffuse update:", err)
		failed = true
	}
	if *check {
		if failed {
			return 1
		}
		return 0
	}
	t := term.New(out)
	t.Blank()
	for _, name := range agents.Names() {
		label := agents.Label(name)
		switch installed := agents.Installed(name); {
		case installed == "":
			t.Say("%s  %s", label, t.Dim("not installed (run 'diffuse setup' to choose it)"))
		case agents.Current(name):
			t.OK(label+" "+installed, "up to date")
		default:
			bar := t.Progress("Updating "+label+" to "+agents.Version(name), label+" "+agents.Version(name))
			var total int64
			if err := agents.Install(ctx, name, func(done, size int64) { total = size; bar.Update(done, size) }); err != nil {
				bar.Fail(err.Error())
				failed = true
				continue
			}
			bar.Done(term.Megabytes(total) + ", checksum verified, still signed in")
		}
	}
	t.Blank()
	if failed {
		return 1
	}
	return 0
}

const releaseDownloadLimit = 128 << 20

// releaseTag accepts only canonical v0.MINOR.PATCH releases, without prereleases.
var releaseTag = regexp.MustCompile(`^v0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// diffuseRelease is the subset of GitHub release metadata needed by the updater.
type diffuseRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// updateDiffuse checks the release channel only on explicit invocation. Development
// and package-managed builds get manual instructions; checks never touch the binary.
// executable is the running binary (os.Executable) and invoked the path the user ran,
// from invokedPath; a replacement happens only when both name the same unlinked file.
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
	var metadata bytes.Buffer
	status, err := fetchRelease(ctx, client, strings.TrimRight(base, "/")+"/repos/arocomputer/diffuse/releases/latest", &metadata, 1<<20)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "diffuse current: %s\n", term.Text(current))
	if status == http.StatusNotFound {
		fmt.Fprintln(out, "diffuse latest: none (no published release)\nupdate available: no")
		return nil
	}
	var latest diffuseRelease
	if err := json.Unmarshal(metadata.Bytes(), &latest); err != nil {
		return errors.New("invalid release metadata")
	}
	if !releaseTag.MatchString(latest.Tag) || latest.Draft || latest.Prerelease {
		return errors.New("latest release must be a published v0.MINOR.PATCH release")
	}
	fmt.Fprintf(out, "diffuse latest: %s\n", latest.Tag)
	if !releaseTag.MatchString(current) {
		fmt.Fprintln(out, "update available: manual install required (development or unsupported build; it will not be replaced)")
		if !check {
			manualRelease(out, latest.Tag, "installing a release would replace this development or unsupported build")
		}
		return nil
	}
	if compareRelease(current, latest.Tag) >= 0 {
		fmt.Fprintln(out, "update available: no (already current or newer; never downgrade)")
		return nil
	}
	fmt.Fprintln(out, "update available: yes")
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
	if status, err := fetchRelease(ctx, client, sumsURL, &sums, 1<<20); err != nil {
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
	status, err = fetchRelease(ctx, client, archiveURL, io.MultiWriter(download, hash), releaseDownloadLimit)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return errors.New("release archive is missing")
	}
	if hex.EncodeToString(hash.Sum(nil)) != want {
		return errors.New("release archive checksum mismatch; refusing to replace diffuse")
	}
	if _, err := download.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := replaceDiffuse(download, executable, strings.TrimSuffix(archive, ".tar.gz")+"/diffuse"); err != nil {
		if os.IsPermission(err) || errors.Is(err, syscall.EROFS) {
			manualRelease(out, latest.Tag, "the executable directory is not writable")
			return nil
		}
		return err
	}
	fmt.Fprintf(out, "diffuse updated to %s (checksum verified; signature not verified)\n", latest.Tag)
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

// releaseURL follows managed downloads' HTTPS-only policy, with literal loopback
// HTTP allowed for offline fakes. Redirects additionally require HTTPS throughout.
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

// invokedPath returns the absolute path the user ran, given os.Args[0] (searched on PATH
// when it has no slash), or "" when it cannot be found. On Linux os.Executable is already
// resolved, so only this path can show that the install is reached through a symlink.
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

// manualInstallReason conservatively avoids source builds, symlinks, known package
// stores and system directories. The invoked path must equal the executable and
// neither it nor any parent directory may be a symlink. A failed write is handled
// separately.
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

// replaceDiffuse extracts only the expected regular binary and renames a unique
// executable beside the running binary, keeping the old binary's permission bits
// (at least owner-executable) and syncing the file and directory so the swap survives
// a crash. Archive paths never become filesystem paths.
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
			return errors.New("release archive does not contain the diffuse binary")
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
			return fmt.Errorf("diffuse was replaced but its directory could not be synced: %v", err)
		}
		defer dir.Close()
		if err := dir.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
			return fmt.Errorf("diffuse was replaced but its directory could not be synced: %v", err)
		}
		return nil
	}
}

// manualRelease prints runnable release-install steps without escalating privileges
// or assuming which package manager owns a binary. Go installations keep their path.
func manualRelease(out io.Writer, tag, reason string) {
	archive := fmt.Sprintf("diffuse_%s_%s_%s.tar.gz", tag, runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(out, "Manual update: %s.\nFor a package-manager install, use that manager's upgrade command.\n", reason)
	fmt.Fprintf(out, "For go install (into your own bin directory):\n  mkdir -p \"$HOME/.local/bin\"\n  GOBIN=\"$HOME/.local/bin\" go install github.com/arocomputer/diffuse/src/cli@%s\n  mv \"$HOME/.local/bin/cli\" \"$HOME/.local/bin/diffuse\"\n", tag)
	fmt.Fprintf(out, "For an archive install (into your own bin directory):\n  mkdir -p \"$HOME/.local/bin\"\n  curl --fail --location --proto '=https' --proto-redir '=https' -O https://github.com/arocomputer/diffuse/releases/download/%s/%s\n  curl --fail --location --proto '=https' --proto-redir '=https' -O https://github.com/arocomputer/diffuse/releases/download/%s/SHA256SUMS\n  grep -E '  (\\./)?%s$' SHA256SUMS | sha256sum --check --strict\n  tar -xzf %s\n  install -m 755 %s/diffuse \"$HOME/.local/bin/diffuse\"\n", tag, archive, tag, regexp.QuoteMeta(archive), archive, strings.TrimSuffix(archive, ".tar.gz"))
	fmt.Fprintln(out, "Then put this directory first on PATH:\n  export PATH=\"$HOME/.local/bin:$PATH\"\nSee docs/development.md for cosign signature verification; the CLI verifies checksums only.")
}
