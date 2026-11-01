package agents

import (
	"os"
	"path/filepath"
)

// forwarded are always passed through so the agent can reach its provider through
// a proxy and verify TLS, with locale preserved. Extra variables must be named in
// PassEnv; PATH is always constructed by Diffuse.
var forwarded = []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR", "LANG", "LC_ALL"}

// environment builds the agent's complete environment. HOME is the agent's private
// directory and the vendor's own config variable points at its state directory in it.
// PATH contains only system tools and the resolved executable's directory, even if
// PassEnv names PATH.
func (c *Vendor) environment(tempDir string) []string {
	env := []string{"HOME=" + c.config.Home, "TMPDIR=" + tempDir, "PATH=/usr/local/bin:/usr/bin:/bin:" + filepath.Dir(c.exe)}
	switch c.config.Kind {
	case Claude:
		env = append(env, "CLAUDE_CONFIG_DIR="+c.state())
	case Codex:
		env = append(env, "CODEX_HOME="+c.state())
	}
	for _, name := range append(append([]string{}, forwarded...), c.config.PassEnv...) {
		if name == "PATH" {
			continue
		}
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// state is the vendor's own directory inside the home (.claude or .codex): the sign-in
// and everything else the agent may write between runs.
func (c *Vendor) state() string { return filepath.Join(c.config.Home, "."+c.config.Kind) }

// bubblewrap exposes only system tools and alternatives, selected DNS/TLS/user
// paths, fresh proc/dev/tmp mounts, the agent's home and executable directory, and this
// run's workspace/output/temp directories. Host binds are read-only except the vendor's
// state directory, output and temp. The home itself is read-only, so the launcher the
// next run resolves (bin, or a symlink standing in for it) cannot be unlinked or renamed
// by the agent and replaced with its own; the executable directory is bound read-only
// after it in case it lies elsewhere. Every bound path is symlink-resolved by the
// caller, so no alias of a writable directory reaches either one writable. Other host
// paths are absent. Network stays shared to reach the model provider.
func (c *Vendor) bubblewrap(workspaceDir, outDir, tempDir string) []string {
	args := []string{"bwrap", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--die-with-parent", "--new-session", "--cap-drop", "ALL"}
	for _, dir := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib64"} {
		if target, err := os.Readlink(dir); err == nil {
			args = append(args, "--symlink", target, dir)
		} else {
			args = append(args, "--ro-bind-try", dir, dir)
		}
	}
	for _, name := range []string{"alternatives", "resolv.conf", "hosts", "nsswitch.conf", "ssl", "ca-certificates", "pki/tls", "pki/ca-trust", "passwd", "group", "localtime", "ld.so.cache"} {
		path := filepath.Join("/etc", name)
		args = append(args, "--ro-bind-try", path, path)
	}
	args = append(args, "--ro-bind-try", "/var/lib/ca-certificates", "/var/lib/ca-certificates",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--ro-bind", c.config.Home, c.config.Home,
		"--bind", c.state(), c.state(),
		"--ro-bind", filepath.Dir(c.exe), filepath.Dir(c.exe),
		"--ro-bind", workspaceDir, workspaceDir,
		"--bind", outDir, outDir, "--bind", tempDir, tempDir,
		"--remount-ro", "/", "--chdir", workspaceDir, "--")
	return args
}
