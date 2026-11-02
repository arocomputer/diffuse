// Package codex describes Codex to the shared agent runner: the build Diffuse pins and
// installs together with its code-mode helper, the flags a review runs with, where its
// state lives and how it signs in. It holds no logic of its own; share runs it and
// agents selects it.
package codex

import "github.com/arocomputer/diffuse/src/agents/share"

// Spec is Codex as Diffuse runs it. To bump the version, change Version, the URLs and
// every SHA-256 of the agent and its helper together (see docs/development.md); a test
// checks they agree.
func Spec() share.Spec {
	return share.Spec{
		Kind: "codex", Label: "Codex", Version: "0.166.0", Binary: "codex", Helper: "codex-code-mode-host",
		Artifacts: map[string]share.Artifact{
			"linux/amd64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-x86_64-unknown-linux-musl.tar.gz", SHA256: "a0bf572d2f93f056c6712a6da348e96078dc84f3885fd7be67807ef389cb3978", Member: "codex-x86_64-unknown-linux-musl"},
			"linux/arm64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-aarch64-unknown-linux-musl.tar.gz", SHA256: "94eb707605ec2646b2e05b7edf7c4e7b3ccf02b16237c34ae9beb8cfb7f810a9", Member: "codex-aarch64-unknown-linux-musl"},
			"darwin/amd64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-x86_64-apple-darwin.tar.gz", SHA256: "db0c38713c36199b12e7c8d1629386c35a4ce8f99e1c9ce72f1725a74df67b57", Member: "codex-x86_64-apple-darwin"},
			"darwin/arm64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-aarch64-apple-darwin.tar.gz", SHA256: "c48824462fc57681eafb0925d97b11b589010475613904f570b42fea53e240d5", Member: "codex-aarch64-apple-darwin"},
		},
		HelperArtifacts: map[string]share.Artifact{
			"linux/amd64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-x86_64-unknown-linux-musl.tar.gz", SHA256: "7588334fd47bc4003d970b70dfd4d1e4578491b1e9baa72976a4c2d7e97590da", Member: "codex-code-mode-host-x86_64-unknown-linux-musl"},
			"linux/arm64":  {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-aarch64-unknown-linux-musl.tar.gz", SHA256: "ac98d1f878e353a16cba711fd47bfef2f6c814109bdd819ee2b6b6d6a19701e7", Member: "codex-code-mode-host-aarch64-unknown-linux-musl"},
			"darwin/amd64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-x86_64-apple-darwin.tar.gz", SHA256: "b35c775d5e5f8d60d05e0de7154e5bbbf320b6d0e28a3237d42cc8a742ccaf65", Member: "codex-code-mode-host-x86_64-apple-darwin"},
			"darwin/arm64": {URL: "https://github.com/openai/codex/releases/download/rust-v0.166.0/codex-code-mode-host-aarch64-apple-darwin.tar.gz", SHA256: "7abd50fe5f033495a7b693c45fb82dc57093a18f1c4ba3e8043577de46c5c7c5", Member: "codex-code-mode-host-aarch64-apple-darwin"},
		},
		State: ".codex", StateEnv: "CODEX_HOME",
		Arguments:  arguments,
		OutputFile: true,
		Login:      []string{"login"},
		Status:     []string{"login", "status"},
	}
}

// arguments runs Codex non-interactively over workspaceDir; the prompt arrives on stdin
// and the final message is written to outputFile. Inside Diffuse's sandbox Codex runs
// without its own, which cannot start there; otherwise it keeps its read-only one.
func arguments(model, workspaceDir, outputFile string, confined bool) []string {
	mode := "read-only"
	if confined {
		mode = "danger-full-access"
	}
	args := []string{"exec", "--sandbox", mode, "--ephemeral", "--skip-git-repo-check", "--color", "never", "-C", workspaceDir, "-o", outputFile}
	if model != "" {
		args = append(args, "-m", model)
	}
	return append(args, "-")
}
