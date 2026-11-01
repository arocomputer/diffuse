# Development

## Prerequisites

Go **1.27.3** (`go.mod` is authoritative; `.go-version` and the container builder must
match, and `./x` sets `GOTOOLCHAIN=local` so an old install fails instead of downloading
another compiler), Git, and a C compiler (race tests). Linux or macOS; native amd64 and
arm64 Linux run in CI, and the agent sandbox needs Linux with
[bubblewrap](https://github.com/containers/bubblewrap). Docker is only for the container
check. No provider credentials, `.env`, database or model calls are needed.

## Commands

Base work on `v2` (the default branch; `v1` is a preserved snapshot) and see
[CONTRIBUTING](../CONTRIBUTING.md) for the branch and PR workflow.

| Command | Behavior |
| --- | --- |
| `./x` / `./x check` | Formatting, docs/pins/dependency-license checks, module tidy diff, vet, race-enabled uncached tests |
| `./x test [args]` | Race-enabled tests; arguments are forwarded to `go test` |
| `./x docs` | Markdown local-file links, Go version pins and dependency licenses; no URL fetching |
| `./x lint` / `./x fmt [--check]` | Formatting, tidy diff and vet / rewrite or check formatting |
| `./x build` | Build `bin/diffuse` |
| `./x smoke` | Build the binary and test it against a disposable local repository; no Docker, no model |
| `./x evals [flags] [DIR]` | Score a profile against labelled cases ([evals](evals.md)); sends their source to the provider and is never part of `check` |
| `./x audit` | Workflow and shell lint, advisory and secret scans with tools already on `PATH` |
| `./x container` | Build the image and run the CLI under a read-only, no-network, non-root runtime |

Other extra arguments are rejected. Checks write normal Go caches and build artifacts but
never rewrite source, and they do not load an operator `.env`.

## What the tests prove

A passing run is not evidence of good findings, a safe agent sandbox or a working
service. Tests sit beside the code and use synthetic temporary Git repositories without
remotes; they read no `.env`, call no provider and fetch nothing.

- `core`, `workspace`, `engine`: identity, evidence and coverage; captured bytes, dirty
  edits, committed-context isolation, base discovery, hostile paths, limits,
  cancellation; both-revision exclusions and overrides.
- `runner`: all three API protocols over fake transports (tool boundaries, credentials,
  redirects, truncation, budgets, cancellation, fail-closed cases).
- `agent`: the environment is scrubbed, output is bounded and killed with its process
  group, and a real bubblewrap run hides a secret in a fake home while keeping the
  change copy read-only (skipped where namespaces are unavailable).
- `cli`: end-to-end reviews against a loopback stub provider (history, `--dry-run`,
  `--publish` against a fake GitHub, agent and hosted-provider profiles, `doctor`).
- `config`, `records`, `github`, `backend`: strict parsing, record lifecycle, idempotent
  publication, stale-head refusal, text neutralization.
- `scripts/evals`: scoring, the verification experiment, and that every shipped corpus
  label points at a real added line.

`./x smoke` additionally drives the real binary through committed versus dirty input,
untracked inclusion, byte-for-byte index preservation and a missing-base failure.

## CI

The required `v2-ci` check depends on `check`, `security` (advisories and secret scans of
source and reachable history) and the native container jobs on amd64 and arm64;
failure, cancellation or a skip fails the aggregate. Do not add path filters or a merge
queue that would leave it pending. Runners and actions are pinned by full commit SHA,
workflows are read-only by default and do not persist credentials, and no test uses a
provider secret.

The container check builds the image (the builder runs `go vet` and the race tests with
networking off), then runs the CLI as UID 10001 with a read-only root, no network, all
capabilities dropped and `no-new-privileges`, capturing a synthetic edit in a tmpfs
repository. It is a packaging regression test, not an agent sandbox; base image digests
are pinned but later apt downloads are not. Use `./x smoke` natively if Docker is
unavailable, and report the container check as not run.

## Repository policy

`v2` is the default branch; `v1` is the preserved Python snapshot, and v2 contains no v1
code. Work goes through a `<type>/<slug>` branch and a PR. The server enforces: required
PR, the `v2-ci` check, resolved conversations, linear history, squash-only merges, no
force pushes and no branch deletion, with the approval count currently zero. Settings
live on the server and can drift; verify them before relying on them. No merge queue is
configured.

## Dependencies and toolchain

The only third-party module is `github.com/BurntSushi/toml`. `./x check` fails if a
module that provides a built package is not under MIT, BSD, ISC or Apache-2.0. Use the
standard module workflow, review `go.sum` changes and run `go mod tidy`. For a Go
update change `go.mod`, `.go-version` and the builder image tag and digest together, and
verify the digest supports both CI architectures.

CI installs pinned `govulncheck`, `actionlint` and Gitleaks; `./x audit` uses what is on
your `PATH` and installs nothing. Advisory scanning needs network access; secret scanning
does not, and its redacted output is not permission to commit credentials.

## Bumping a managed agent

`src/managed` pins each agent's version, download URLs and SHA-256 for linux and darwin on
amd64 and arm64; a test checks they are well formed. To bump Claude Code, read the new
`manifest.json` at `https://downloads.claude.ai/claude-code-releases/VERSION/manifest.json`
for the four platforms' checksums; for Codex, take each `codex-*.tar.gz` asset's
`digest` from the GitHub release (`gh api repos/openai/codex/releases/tags/rust-vVERSION`).
Update the version, URLs and hashes together, run `./x check`, then run `diffuse setup`
against the new pin and a real review before merging, since the adapters depend on the
agent's flags.

## Releasing

Nothing has been released: no tag exists and `.github/workflows/release.yml` has never
run. Tags are `v0.MINOR.PATCH`; the module path has no `/v2` suffix, so a `v2.x.y` tag
would break `go install …@VERSION`. Move to `v1.0.0` only when the command line, config
file and saved-review format are meant to be stable.

A release is static `diffuse` binaries (`CGO_ENABLED=0`, `-trimpath`) for linux and
darwin on amd64 and arm64, each archive carrying `LICENSE`, `NOTICE` and `TRADEMARKS.md`,
plus `SHA256SUMS` and a CycloneDX SBOM (`go run ./scripts/sbom VERSION`). Cutting one:

1. Merge to `v2` and let CI pass on both architectures.
2. Tag the commit: `git tag -s v0.1.0 && git push origin v0.1.0`.
3. The workflow runs `./x check`, builds the four binaries with the version stamped in
   (`diffuse version`), checksums them, attests build provenance and the SBOM, and stages
   a **draft** GitHub release. It never publishes.
4. Download the draft, run `sha256sum --check SHA256SUMS` and
   `gh attestation verify FILE --repo arocomputer/diffuse`, run one real review, then
   publish the draft by hand.

Undecided: a container registry and image name, a support policy, package managers, and a
documentation site. The action versions pinned in the workflow were looked up when it was
written and have not been exercised.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Go version or stdlib API error | Install the version in `go.mod`; toolchain switching is disabled |
| Race compiler error | Install a C compiler and enable CGO |
| `git … failed` during capture | Confirm a committed `HEAD`, supported files and a locally available base; diagnostics omit raw Git stderr because it can quote source |
| Symlink, submodule or size error | These fail by design; see [how it works](how-it-works.md#capture) |
| `bubblewrap` missing or not allowed | Install it and check unprivileged user namespaces, or set `sandbox = "none"` knowing the consequences ([agents](agents.md)) |
| Docs check fails | Fix or remove the missing local link destination |
