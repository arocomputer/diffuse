package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// forwarded are always passed through so the agent can reach its provider through
// a proxy and verify TLS; everything else must be named in PassEnv.
var forwarded = []string{"PATH", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR", "LANG", "LC_ALL"}

// environment builds the agent's complete environment. HOME is the agent's private
// state directory, so the operator's real home and credentials are not inherited.
func (c *Client) environment(tempDir string) []string {
	env := []string{"HOME=" + c.config.Home, "TMPDIR=" + tempDir}
	switch c.config.Kind {
	case Claude:
		env = append(env, "CLAUDE_CONFIG_DIR="+filepath.Join(c.config.Home, ".claude"))
	case Codex:
		env = append(env, "CODEX_HOME="+filepath.Join(c.config.Home, ".codex"))
	}
	for _, name := range append(append([]string{}, forwarded...), c.config.PassEnv...) {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// bubblewrap returns the sandbox prefix: the whole filesystem read-only, the
// operator's home and /root and /run hidden, a fresh /tmp, and only the agent's
// state directory and this run's output and temp directories writable. Network
// stays shared because the agent must reach its model provider.
func (c *Client) bubblewrap(workspaceDir, outDir, tempDir string) []string {
	args := []string{"bwrap", "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--tmpfs", "/run", "--ro-bind-try", "/run/systemd/resolve", "/run/systemd/resolve", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--die-with-parent", "--new-session", "--cap-drop", "ALL"}
	hidden := []string{"/root"}
	if user, err := os.UserHomeDir(); err == nil && user != "/" {
		hidden = append(hidden, user)
	}
	for _, dir := range hidden {
		args = append(args, "--tmpfs", dir)
	}
	// The agent binary and the PATH directories may live inside a hidden directory,
	// including /tmp and /run, which are also replaced.
	replaced := append(append([]string{}, hidden...), "/tmp", "/run")
	exposed := map[string]bool{}
	candidates := filepath.SplitList(os.Getenv("PATH"))
	candidates = append(candidates, filepath.Dir(c.exe))
	if real, err := filepath.EvalSymlinks(c.exe); err == nil {
		candidates = append(candidates, filepath.Dir(real))
	}
	for _, dir := range candidates {
		for _, root := range replaced {
			if dir != "" && filepath.IsAbs(dir) && (dir == root || strings.HasPrefix(dir, root+string(filepath.Separator))) && !exposed[dir] {
				exposed[dir] = true
				args = append(args, "--ro-bind-try", dir, dir)
			}
		}
	}
	args = append(args, "--bind", c.config.Home, c.config.Home, "--ro-bind", workspaceDir, workspaceDir, "--bind", outDir, outDir, "--bind", tempDir, tempDir, "--chdir", workspaceDir, "--")
	return args
}
