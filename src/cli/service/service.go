// Package service manages one per-user Diffuse service on Linux and macOS.
package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/store/home"
)

var errForeign = errors.New("belongs to another installation or Diffuse home")

const label = "computer.aro.diffuse"
const unit = "diffuse.service"

type service struct {
	path, marker, base string
	mac                bool
}

func locate(base string) (service, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return service{}, err
	}
	s := service{base: base, mac: runtime.GOOS == "darwin"}
	marker := fmt.Sprintf("Managed by Diffuse %x", sha256.Sum256([]byte(base)))
	if s.mac {
		s.path = filepath.Join(user, "Library", "LaunchAgents", label+".plist")
		s.marker = xml.Header + "<!-- " + marker + " -->"
	} else {
		config, err := os.UserConfigDir()
		if err != nil {
			return s, err
		}
		s.path = filepath.Join(config, "systemd", "user", unit)
		s.marker = "# " + marker
	}
	return s, nil
}

func (s service) installed() (bool, error) {
	data, err := home.ReadFile(s.path, 65536)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.HasPrefix(data, []byte(s.marker+"\n")) {
		return false, fmt.Errorf("%s %w", s.path, errForeign)
	}
	return true, nil
}

// Running probes the review lock without holding it between status updates.
func Running(base string) (bool, error) {
	dir, err := os.Open(home.GitHubDir(base))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer dir.Close()
	err = syscall.Flock(int(dir.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

// CheckBinary compares the managed launch command with the current executable.
func CheckBinary(base string) error {
	s, err := locate(base)
	if err != nil {
		return err
	}
	if installed, err := s.installed(); !installed || err != nil {
		return err
	}
	data, err := home.ReadFile(s.path, 65536)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	expected, err := s.definition(exe, "")
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(expected, "\n") {
		if strings.HasPrefix(line, "ExecStart=") || strings.HasPrefix(line, "<key>ProgramArguments") {
			if !bytes.Contains(data, []byte("\n"+line+"\n")) {
				return errors.New("service uses another binary. Run diffuse down then diffuse up with this installation")
			}
		}
	}
	return nil
}

// Enabled reports whether this home has automatic startup configured.
func Enabled(base string) (bool, error) {
	s, err := locate(base)
	if err != nil {
		return false, err
	}
	installed, err := s.installed()
	if errors.Is(err, errForeign) {
		return false, nil
	}
	if err != nil || !installed || s.mac {
		return installed, err
	}
	output, err := exec.Command("systemctl", "--user", "is-enabled", unit).Output()
	if err != nil && strings.TrimSpace(string(output)) != "disabled" {
		return false, errors.New("cannot determine diffuse.service state")
	}
	return err == nil, nil
}

func (s service) definition(exe, path string) (string, error) {
	for _, value := range []string{exe, path, s.base} {
		if strings.ContainsAny(value, "\r\n\x00") {
			return "", errors.New("invalid service path")
		}
	}
	if s.mac {
		escape := func(value string) string {
			var b strings.Builder
			xml.EscapeText(&b, []byte(value))
			return b.String()
		}
		return fmt.Sprintf(`%s
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>up</string><string>--foreground</string></array>
<key>EnvironmentVariables</key><dict>
<key>PATH</key><string>%s</string>
<key>DIFFUSE_HOME</key><string>%s</string>
</dict>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>ExitTimeOut</key><integer>45</integer>
</dict></plist>
`, s.marker, label, escape(exe), escape(path), escape(s.base)), nil
	}
	quote := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%")
	return fmt.Sprintf(`%s
[Unit]
Description=Diffuse automatic reviews

[Service]
Type=exec
ExecStart="%s" up --foreground
Environment="PATH=%s" "DIFFUSE_HOME=%s"
Restart=on-failure
RestartSec=10
TimeoutStopSec=45
UMask=0077

[Install]
WantedBy=default.target
`, s.marker, quote.Replace(exe), quote.Replace(path), quote.Replace(s.base)), nil
}

func control(program string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = "/"
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s failed (%w)", program, args[0], err)
	}
	return nil
}

func (s service) checkUnit() error {
	out, err := exec.Command("systemctl", "--user", "show", unit, "-p", "FragmentPath", "--value").Output()
	if err != nil {
		return errors.New("systemd user manager unavailable, use diffuse up --foreground")
	}
	if path := strings.TrimSpace(string(out)); path != "" && path != s.path {
		return fmt.Errorf("another service uses %s", unit)
	}
	return nil
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// Start installs a persistent user service. Never serialize the shell environment.
func Start(base string) error {
	s, err := locate(base)
	if err != nil {
		return err
	}
	if runtime.GOOS != "linux" && !s.mac {
		return errors.New("use diffuse up --foreground on this platform")
	}
	installed, err := s.installed()
	if err != nil {
		return err
	}
	if s.mac {
		if !installed && control("launchctl", "print", domain()+"/"+label) == nil {
			return errors.New("another LaunchAgent uses " + label)
		}
	} else if err := s.checkUnit(); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := s.install(exe); err != nil {
		return err
	}
	if s.mac {
		if control("launchctl", "print", domain()+"/"+label) == nil {
			if err := control("launchctl", "bootout", domain()+"/"+label); err != nil {
				return err
			}
		}
		if err := control("launchctl", "bootstrap", domain(), s.path); err != nil {
			return errors.Join(err, os.Remove(s.path))
		}
		return nil
	}
	if err := control("systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	if err := control("systemctl", "--user", "enable", "--now", unit); err != nil {
		return errors.Join(err, Stop(base))
	}
	return nil
}

// Stop also removes autostart so a stopped reviewer stays stopped after reboot.
func Stop(base string) error {
	s, err := locate(base)
	if err != nil {
		return err
	}
	installed, err := s.installed()
	if err != nil || !installed {
		return err
	}
	if s.mac {
		if control("launchctl", "print", domain()+"/"+label) == nil {
			if err := control("launchctl", "bootout", domain()+"/"+label); err != nil {
				return err
			}
		}
	} else {
		if err := s.checkUnit(); err != nil {
			return err
		}
		return control("systemctl", "--user", "disable", "--now", unit)
	}
	return os.Remove(s.path)
}

// Remove deletes a disabled systemd unit during uninstall.
func Remove(base string) error {
	s, err := locate(base)
	if err != nil {
		return err
	}
	installed, err := s.installed()
	if errors.Is(err, errForeign) {
		return nil
	}
	if err != nil || !installed {
		return err
	}
	enabled, err := Enabled(base)
	if err != nil || enabled {
		return errors.New("run diffuse down before uninstalling")
	}

	if err := os.Remove(s.path); err != nil {
		return err
	}
	if !s.mac {
		return control("systemctl", "--user", "daemon-reload")
	}
	return nil
}

func (s service) install(exe string) error {
	var dirs []string
	for _, tool := range []string{"git", "bun", "gh"} {
		path, err := exec.LookPath(tool)
		if err != nil && tool == "gh" {
			continue
		}
		if err != nil {
			return err
		}
		if !filepath.IsAbs(path) {
			return fmt.Errorf("use an absolute PATH for %s", tool)
		}
		dir := filepath.Dir(path)
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	for _, dir := range []string{"/usr/bin", "/bin"} {
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	def, err := s.definition(exe, strings.Join(dirs, ":"))
	if err != nil {
		return err
	}
	if err := home.WriteFile(s.path, []byte(def)); err != nil {
		return err
	}
	return nil
}
