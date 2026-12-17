# Development

## Prerequisites

Go **1.27.5** (`go.mod` is authoritative and `.go-version` must match; `./x` sets
`GOTOOLCHAIN=local` and checks the version first, so an old install fails with a clear
message instead of downloading another compiler), Git, and a C compiler (race tests).
Linux or macOS: CI runs Linux amd64, Linux arm64 and macOS (Apple silicon), and the agent
sandbox needs Linux with [bubblewrap](https://github.com/containers/bubblewrap). No
provider credentials, `.env`, database or model calls are needed.

Install Bun **1.4.5** (`.bun-version`) and run
`bun install --frozen-lockfile --ignore-scripts` in a trusted development checkout.
The sole bundled library is [@arocomputer/ai](https://github.com/arocomputer/ai).
The lockfile currently pins the compiled 0.1.0 package by Git commit pending
npm publication. Upgrade the dependency, NOTICE and SBOM together. Run
`./x worker` after editing `src/agents/diffuse/worker.ts` or changing the library.
Commit the generated JS so `go install` can embed it without fetching npm packages.
Worker tests start Bun with a fake fetch and disposable credentials.

## Commands

Base work on `main` (the default branch; `v1` is a preserved snapshot) and see
[CONTRIBUTING](../CONTRIBUTING.md) for the branch and PR workflow.

| Command | Behavior |
| --- | --- |
| `./x worker` | Rebuild the embedded Bun worker |
| `./x` / `./x check` | TypeScript, worker licenses and reproducibility, formatting, docs/pins/dependency-license checks, the import rules between the packages under `src` ([src/README.md](../src/README.md)) and one-word Go file names, module tidy diff, vet, race-enabled uncached tests (including release tools and native packaging) |
| `./x test [args]` | Race-enabled tests; args go to `go test` and default to all packages, including `.github/release/...` (`./x test ./src/cli/manage -run Setup`) |
| `./x docs` | Markdown local-file links, Go version pins and dependency licenses; no URL fetching |
| `./x lint` / `./x fmt [--check]` | Formatting, tidy diff, vet, actionlint and shellcheck / rewrite or check formatting |
| `./x package-check` | Build and verify a native release archive and test the SBOM generator offline |
| `./x smoke` | Build the program and test it against a disposable local repository; no model |
| `./x providers` | Regenerate the provider table from models.dev (network; run when releasing) and print newer models to consider |
| `./x evals [flags] [DIR]` | Score the configured reviewer against labelled cases ([evals](evals.md)); sends their source to the provider and is never part of `check` |
| `./x audit` | Workflow and shell lint, advisory and secret scans with tools already on `PATH` |
| `./x help` | The command list |

Other extra arguments are rejected. Checks write normal Go caches and build artifacts but
never rewrite source, and they do not load an operator `.env`.

## Running it

`go run . review --base main` runs the working tree's code; `go install .` puts a
`diffuse` on `PATH` (in `go env GOBIN`, else `go env GOPATH`/bin). Both use
`~/.diffuse`: run `setup` there once, and Diffuse's own Claude Code and Codex stay
signed in across rebuilds. For a second instance that cannot touch your daily one, point
`DIFFUSE_HOME` at another directory. Every review prints a `log` line with the path of
the reviewer's own output for the run, kept beside the saved review; `diffuse review
show ID` prints it again. The first live check of a change is one labelled case against
the configured reviewer, `./x evals evals/defects/path-traversal`.

## What the tests prove

A passing run is not evidence of good findings, a safe agent sandbox or a working
service. Tests sit beside the code and use synthetic temporary Git repositories without
remotes; they read no `.env`, call no provider and fetch nothing.

- `engine/report`, `engine/capture`, `engine`: identity, evidence and coverage; captured
  bytes, dirty edits, committed-context isolation, base discovery, hostile paths, limits,
  cancellation; the unified diff per changed file and its removal for withheld files;
  the guidance file read from the base revision within its bounds; both-revision
  exclusions and overrides; the verification pass (a confirmed candidate kept and an unconfirmed one
  saved, a verifier that fails, is cancelled or did not read a candidate's file dropping
  nothing, no run without findings, the candidate list bound).
- `engine/capture` (`load`): the loader that reads a materialized directory back
  (round trip, symlinks and special files refused).
- `agents/share/tools`, `agents/share/sandbox`, `agents/share` (`instructions`): each rule of the review tools (a wrong quote refused with the true line and the
  retry stored with it, non-commentable and blank lines, duplicates, `completed` refused while a file
  is unread, an empty file read at end-of-file but not a file whose line is too long to
  return, withheld files forcing `partial`, a refusal withdrawing a finish accepted in the
  same response, an unfinished session partial, the event stream surviving a kill);
  with `bash`, coverage declared by `finish` and `read`/`search` gone; the `bash` tool's
  output and timeout bounds, and a real-sandbox run (skipped where namespaces are
  unavailable) reading the copy, refused a sentinel beside the checkout and a write,
  seeing no operator environment and no host listener, and killed at its limit; the one
  brief shared by the tool reviewer and the agents, the agents keeping the JSON object.
- `agents/diffuse`: the `diffuse` reviewer's two provider protocols over fake transports speaking
  tool calls (a read-report-finish run with measured coverage, the diff and commentable
  ranges in the first message with the oversized diff cut by whole files, refusals as
  error results, a refused report keeping any finish of its response from ending the run,
  prose answered by one reminder, credentials, redirects, truncation, budgets,
  cancellation, fail-closed cases; bash offered only with a sandbox, and a real
  sandboxed run where the host allows it).
- `agents/share` (`run`, `login`, `install`): the environment is scrubbed, output is bounded and killed with its process
  group, what the agent printed on stderr is kept as the run's log, and a real bubblewrap run hides sentinels in a fake home PATH directory and
  another host directory outside the allowlist while keeping the change copy read-only,
  and cannot replace its executable through a symlinked agent home or by swapping out
  the launcher symlink in its read-only home.
  Doctor also runs a stand-in inside the sandbox (skipped where namespaces are
  unavailable; the host sentinels need a checkout outside `/tmp`).
- `cli/review`, `cli/manage`, `cli/complete`, `cli/term`, `cli`: end-to-end reviews against a loopback stub provider (history, `--dry-run`,
  `--verify` and `verify = true` with `show --all`, the already-reported list reaching
  the model under `--publish`, commit metadata unable to change the selected reviewer,
  `--publish` against a fake GitHub, agent reviewers and the `diffuse` reviewer with hosted
  and local providers, the guidance file reaching the model from the base revision,
  `doctor`; the stub model reads through `bash` on a host with a sandbox and through
  `read` elsewhere),
  golden files for the terminal renderer (plain and colored, narrow, a real saved review
  without severity, clean, failed), and release updates against a loopback fake
  (checksums, atomic replacement, read-only checks, manual fallbacks and rejected HTTP
  redirects).
- `store/config`, `store/reviews`, `publish/github`: strict parsing, record lifecycle, the log kept beside the record, the summary comment
  created then edited in place (or replaced when it cannot be edited), findings never
  posted twice (only a marker by the publisher's own bot login counts), the bot's own
  findings read back newest first for the next run, stale-head refusal, text
  neutralization, golden files for each body.

Golden files live in a `testdata` directory beside the renderer; after an intended
output change run `go test ./src/cli/review ./src/publish/github -update` and review the diff.
- `scripts/evals`: scoring, the verification experiment, and that every shipped corpus
  label points at a real added line.

`./x smoke` additionally drives the real binary through committed versus dirty input,
new-file inclusion, byte-for-byte index preservation and a missing-base failure.

## CI

The required `v2-ci` check is an aggregate that depends on `test` (`./x check` and
`./x smoke` on Linux amd64, Linux arm64 and macOS), `lint` (workflows and shell) and
`security` (advisories and secret scans of source and reachable history); failure,
cancellation or a skip in any of them fails it. The aggregate keeps its name because the
branch protection rule requires that exact string. Do not add path filters or a merge
queue that would leave it pending. Runners and actions are pinned by full commit SHA,
workflows are read-only by default and do not persist credentials, and no test uses a
provider secret. There is no container image: Diffuse is a CLI, and the agent sandbox is
bubblewrap, not Docker.

## Repository policy

`main` is the default branch; `v1` is the preserved Python snapshot, and v2 contains no v1
code. Work goes through a `<type>/<slug>` branch and a PR. The server enforces: required
PR, the `v2-ci` check, resolved conversations, linear history, squash-only merges, no
force pushes and no branch deletion, with the approval count currently zero. Settings
live on the server and can drift; verify them before relying on them. No merge queue is
configured.

## Dependencies and toolchain

The third-party modules are `github.com/BurntSushi/toml` (the config file),
`golang.org/x/term` (terminal size) and `golang.org/x/sys` (its dependency). `./x check`
fails if a module that provides a built package is not under MIT, BSD, ISC or Apache-2.0.
Use the standard module workflow, review `go.sum` changes and run `go mod tidy`. For a Go
update change `go.mod` and `.go-version` together; `./x check` verifies they agree.

Dependabot opens one weekly pull request for dependency and GitHub Actions updates. Review changes and required checks before merging.

CI installs pinned `govulncheck`, `actionlint` and Gitleaks; `./x audit` uses what is on
your `PATH` and installs nothing. Advisory scanning needs network access; secret scanning
does not, and its redacted output is not permission to commit credentials.

## Bumping a managed agent

`src/agents/claude/claude.go` and `src/agents/codex/codex.go` pin each agent's version, download
URLs and SHA-256 for linux and darwin on amd64 and arm64; a test checks they are well formed. To bump Claude Code, read the new
`manifest.json` at `https://downloads.claude.ai/claude-code-releases/VERSION/manifest.json`
for the four platforms' checksums; for Codex, take each `codex-*.tar.gz` asset's
`digest` from the GitHub release (`gh api repos/openai/codex/releases/tags/rust-vVERSION`).
Update the version, URLs and hashes together, run `./x check`, then run `diffuse setup`
against the new pin and a real review before merging, since the adapters depend on the
agent's flags.

## Releasing

**Proposed until the first release.** Nothing has been released: no tag exists and
`.github/workflows/release.yml` has never run. Tags must be canonical `v0.MINOR.PATCH`
(no leading zeroes, suffixes or prereleases), and their commits must be reachable from
`main`. The module path has no `/v2` suffix, so a `v2.x.y` tag would break
`go install …@VERSION`. A move to v1 requires a separate policy and workflow change.

Release-only tooling lives under `.github/release/`; general developer checks stay
under `scripts/` and are exposed by `./x`. Go's `./...` skips hidden directories,
so `./x check`, `./x test` and `./x lint` explicitly include the release packages.
From the root, `VERSION=v0.1.0 GOOS=linux GOARCH=amd64
.github/release/package.sh [DIR]` builds one archive in `DIR` (default `dist`)
without publishing. `./x package-check` builds in a temporary directory by default.
To verify an existing archive, set `VERSION`, `DIFFUSE_PACKAGE_DIR` and
`DIFFUSE_PACKAGE_PLATFORM` (for example `linux_amd64`) when running that check.
The release workflow verifies the exact archive before uploading it; local checks
also execute the packaged native binary to verify its version. Cross-platform
archives get content and mode checks, without execution.

Release assets are:

- `diffuse_<version>_<os>_<arch>.tar.gz` for `linux/amd64`, `linux/arm64`,
  `darwin/amd64` and `darwin/arm64`. Each contains a directory matching the archive
  stem, with `diffuse`, `LICENSE`, `NOTICE` and `TRADEMARKS.md`. Binaries are built with
  `CGO_ENABLED=0`: the Linux binaries are static and the macOS binaries link only the
  system libraries. They are built with `-trimpath` and stamped using
  `-ldflags "-s -w -X github.com/arocomputer/diffuse/src/cli/manage.version=${VERSION}"`.
- `diffuse.cdx.json`, the CycloneDX SBOM for linked Go modules and the embedded AI client from `go run ./.github/release/sbom VERSION`.
- `SHA256SUMS`, covering all four archives **and the SBOM**.
- `SHA256SUMS.bundle.json`, a cosign keyless signature bundle for `SHA256SUMS`,
  using the release workflow's GitHub OIDC identity and transparency log.

Build provenance and SBOM attestations are also retained. Every action stays pinned
by commit SHA. Only the `draft` job has `id-token: write`, for signing and attestations;
other jobs have only read access. The workflow refuses malformed tags, commits off
`main` and any missing expected archive. It creates a **draft**, never publishes it.

**First-release blocker:** the workflow intentionally has empty `COSIGN_URL` and
`COSIGN_SHA256` pins. They could not be established offline. Before using it, a maintainer
must select a cosign release supporting `sign-blob --bundle` and `verify-blob --bundle`,
independently verify its official `cosign-linux-amd64` download URL and SHA-256, and fill
both literal values in the workflow through a PR. The install step fails closed while
these are unset. It downloads over HTTPS only, verifies the pinned SHA-256 before
execution, and adds no action. Do not bypass that check or use a made-up checksum.

Once those pins and the artifact identity/policy are agreed, the proposed release steps are:

1. Merge to `main` and let all `v2-ci` checks pass. Locally run `./x lint`, `./x check`
   and `./x smoke`. Advisory checks and managed-agent live verification remain the
   separate maintainer checks described above; offline tests prove no model quality.
2. From an up-to-date `main`, choose an unused canonical tag. For example, for a future
   first release: `git tag -s v0.1.0`, then `git push origin v0.1.0`. These are maintainer
   release operations, not part of local validation.
3. The workflow checks tag ancestry and format, runs `./x check`, builds all four
   archives, verifies their layout and notices, generates the SBOM and explicit checksum
   manifest, runs
   `cosign sign-blob --yes --bundle dist/SHA256SUMS.bundle.json dist/SHA256SUMS`,
   attests the archives and stages the draft release.
4. Download all draft assets into an empty directory with
   `gh release download v0.1.0 --repo arocomputer/diffuse --dir ./release-verify`.
   Authenticated draft access requires a maintainer. In that directory, verify the
   signature and every checksum using the commands below, then verify attestations.
   Check the native binary's `diffuse version`, run a real review, and confirm all four
   archives contain their binary and notices.
5. Publish the reviewed draft by hand only after those checks pass. A draft is not
   visible to `diffuse update`; it uses GitHub's latest published release endpoint.

To verify a manifest and **all** assets, with a trusted cosign supporting bundles and
GNU `sha256sum` (coreutils on macOS), run in the downloaded assets directory. Replace
`v0.1.0` with the actual tag; the certificate identity must match that exact tag:

```sh
version=v0.1.0
cosign verify-blob \
  --bundle SHA256SUMS.bundle.json \
  --certificate-identity "https://github.com/arocomputer/diffuse/.github/workflows/release.yml@refs/tags/${version}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  SHA256SUMS
sha256sum --check --strict SHA256SUMS
for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
  gh attestation verify "diffuse_${version}_${platform}.tar.gz" --repo arocomputer/diffuse
done
```

Stop on any verification failure. For a published release, a person installing only
one platform can instead download its archive, `SHA256SUMS` and the bundle:

```sh
version=v0.1.0                     # future example only
archive="diffuse_${version}_linux_amd64.tar.gz"  # choose your OS and architecture
base="https://github.com/arocomputer/diffuse/releases/download/${version}"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/$archive"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/SHA256SUMS"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/SHA256SUMS.bundle.json"
cosign verify-blob \
  --bundle SHA256SUMS.bundle.json \
  --certificate-identity "https://github.com/arocomputer/diffuse/.github/workflows/release.yml@refs/tags/${version}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  SHA256SUMS
grep -F "  $archive" SHA256SUMS | sha256sum --check --strict
```

Run the verification commands individually and stop on failure before extracting.
`sha256sum --check` without filtering is appropriate only when all five checksummed
assets are present. A bare checksum does not authenticate a release; verify the cosign
bundle against the exact workflow identity and issuer first.

`diffuse update` is an explicit user action and the only time the CLI contacts GitHub
on its own behalf. It checks HTTPS release metadata and the archive checksum, but
**does not verify the cosign signature** (there is no cosign dependency in the CLI).
Manual verification above authenticates the manifest. See [usage](usage.md#update)
for limits, the loopback-test override and manual-install behavior.

Undecided: a support policy, package managers and a documentation site. The pinned
action versions and signing flow have not been exercised in a real release.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Go version or stdlib API error | Install the version in `go.mod`; toolchain switching is disabled |
| Race compiler error | Install a C compiler and enable CGO |
| `git … failed` during capture | Confirm a committed `HEAD`, supported files and a locally available base; diagnostics omit raw Git stderr because it can quote source |
| Symlink, submodule or size error | These fail by design; see [how it works](how-it-works.md#capture) |
| `bubblewrap` missing or not allowed | Install it and check unprivileged user namespaces, or set `sandbox = "none"` knowing the consequences ([agents](agents.md)) |
| Docs check fails | Fix or remove the missing local link destination |
