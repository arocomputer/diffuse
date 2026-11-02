// Package claude describes Claude Code to the shared agent runner: the build Diffuse
// pins and installs, the flags a review runs with, where its state lives and how it
// signs in. It holds no logic of its own; share runs it and agents selects it.
package claude

import "github.com/arocomputer/diffuse/src/agents/share"

// Spec is Claude Code as Diffuse runs it. To bump the version, change Version, the URLs
// and every SHA-256 together (see docs/development.md); a test checks they agree.
func Spec() share.Spec {
	return share.Spec{
		Kind: "claude", Label: "Claude Code", Version: "2.1.314", Binary: "claude",
		Artifacts: map[string]share.Artifact{
			"linux/amd64":  {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/linux-x64/claude", SHA256: "4487042b4c4f5d88d4568f68ae98aae0b1ffae58864cf57fb868641bc5f84594"},
			"linux/arm64":  {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/linux-arm64/claude", SHA256: "a66c0a8f5d0c87a439953d797985192bbcbaefbce2e0d7b2eaa8df30ef0f3ef2"},
			"darwin/amd64": {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/darwin-x64/claude", SHA256: "404779a308a358ecec8b25c8bccf0ce79a94cf261d12cb74065518d189c174f8"},
			"darwin/arm64": {URL: "https://downloads.claude.ai/claude-code-releases/2.1.314/darwin-arm64/claude", SHA256: "21d6e7b9a6f07b4cfcb7df13760b3b72aa25e084e13a5354413382987ba832ed"},
		},
		State: ".claude", StateEnv: "CLAUDE_CONFIG_DIR",
		Arguments: arguments,
		Login:     []string{"auth", "login"},
		Status:    []string{"auth", "status"},
	}
}

// arguments runs Claude Code non-interactively with read-only tools; the prompt arrives
// on stdin and the final message on stdout.
func arguments(model, _, _ string, _ bool) []string {
	args := []string{"-p", "--tools", "Read,Grep,Glob", "--permission-mode", "dontAsk", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}
