# Development

## Prerequisites

Go **1.27.5** (`go.mod` is authoritative and `.go-version` must match; `./x` sets
`GOTOOLCHAIN=local` and checks the version first, so an old install fails with a clear
message instead of downloading another compiler), Git, and a C compiler (race tests).
Linux or macOS: CI runs Linux amd64, Linux arm64 and macOS (Apple silicon). No
provider credentials, `.env`, database or model calls are needed.

Install Bun **1.4.5** (`.bun-version`) and run
`./x setup` in a trusted development checkout. It downloads Go modules and runs
`bun install --frozen-lockfile --ignore-scripts`. Setup runs the locked copy of
Husky to set this checkout's `core.hooksPath` to `.husky/_`. The pre-commit hook
checks staged files for conflict markers and Go formatting. It scans staged
changes for secrets if Gitleaks is installed and warns if it is missing.
The pre-push hook runs `go vet ./...`.

The CLI’s sole bundled library is [@arocomputer/ai](https://github.com/arocomputer/ai).
The lockfile pins a Git commit. The worker check and SBOM share the
[reviewed library version](../../scripts/release/sbom/ai.version). To update the library,
pin the new commit in `package.json`, run `bun install --ignore-scripts` and review
the lockfile, license, runtime dependencies and NOTICE. Update the version pin and
notices together. Run
`./x worker` after editing `src/harness/worker.ts` or changing the library.
Commit the generated JS so `go install` can embed it without fetching npm packages.
Worker tests start Bun with disposable credentials and use either a stubbed
fetch or a loopback HTTP server streaming scripted replies.

The [GitHub App Worker](../../src/services/index.ts) runs independently of the
embedded worker. Run `bun --no-env-file test ./src/services` for its offline
HTTP and signature tests. The [Wrangler config](../../src/services/wrangler.jsonc)
limits the [public routes](github.md#worker-operations). The Worker uses the
MIT-licensed `jose` package for JWT verification and signing. Preserve its
license in the deployed bundle. The CLI does not include this package.

## Commands

Base work on `main` (the default branch; `v1` is a preserved snapshot) and see
[CONTRIBUTING](../../CONTRIBUTING.md) for the branch and PR workflow.

| Command | Behavior |
| --- | --- |
| `./x setup` | Download Go modules, install locked Bun dependencies and enable the Git hooks |
| `./x worker` / `./x worker --check` | Rebuild the embedded worker or verify types, license, notices and bundled bytes without writing |
| `./x` / `./x check` | TypeScript, GitHub App endpoint tests, worker licenses and reproducibility, formatting, docs/pins/dependency-license checks, the import rules between the packages under `src` ([src/README.md](../../src/README.md)) and one-word Go file names, module tidy diff, vet, race-enabled uncached tests (including release tools and native packaging) and a built CLI smoke test |
| `./x test [args]` | Race-enabled tests; args go to `go test` and default to all packages, including `scripts/release/...` (`./x test ./src/cli/manage -run Setup`) |
| `./x docs` | Markdown local-file links, Go version pins and dependency licenses; no URL fetching |
| `./x lint` | Check formatting, tidy diff, vet, unused Go code, workflows and shell scripts |
| `./x unused` | Check unused Go declarations, discarded assignments and unreachable functions in the CLI, application and scripts |
| `./x fmt [--check]` | Write Go formatting or check it without writing |
| `./x package-check` | Build and verify a native release archive and test the SBOM generator offline |
| `./x smoke` | Build the program and test it against a disposable local repository; no model |
| `./x providers` | Regenerate the provider table from models.dev (network; run when releasing) and print newer models to consider |
| `./x browser` | Exercise recorded UI review against a disposable cart site with real Chromium and a scripted model. Requires [browser setup](../browser.md). |
| `./x shell` | Check `x` and standalone shell scripts with ShellCheck |
| `./x workflows` | Run actionlint with ShellCheck and `./x shell` |
| `VERSION=v0.1.0 ./x manifest` | Generate the release SBOM and checksums from four local archives |
| `./x security` | Check Go advisories and scan the working tree and reachable history with Gitleaks |
| `./x audit` | Run `workflows` and `security` using tools on `PATH` |
| `./x help` | The command list |

The TypeScript check rejects unused locals and parameters, missing returns,
switch fallthrough and unchecked indexed access. `./x unused` runs pinned
Staticcheck and deadcode versions with `go run`, downloading them on first use.

Other extra arguments are rejected. Checks write normal Go caches and build artifacts but
never rewrite source, and they do not load an operator `.env`.

## Running it

`go run . review --base main` runs the working tree's code; `go install .` puts a
`diffuse` on `PATH` (in `go env GOBIN`, else `go env GOPATH`/bin). Both use
`~/.diffuse` for provider settings and review history. To isolate a test run, point
`DIFFUSE_HOME` at another directory. When a review saves tool events, the `log` line points to the
private file beside the saved review. `diffuse review
show ID` prints it again.

## What the tests prove

A passing run is not evidence of good findings or a working
service. Tests sit beside the code and use synthetic temporary Git repositories without
remotes; they read no `.env`, call no provider and fetch nothing.

- `engine/report`, `engine/capture`, `engine`: identity, evidence and coverage; captured
  bytes, dirty edits, committed-context isolation, base discovery, hostile paths, limits,
  cancellation; the unified diff per changed file and its removal for withheld files;
  root and directory guidance filtered and bounded on the base revision; both-revision
  exclusions and overrides, cross-file Go hints and physical citation lines.
- `harness/tools` checks anchors and caller citations against returned head
  lines. Tests cover incorrect quotes and retries, invalid anchors, duplicates,
  unread files, empty files, oversized lines, withheld files and unfinished
  sessions. They also check that the event log survives an interruption.
- `harness` exercises all three protocols with simulated replies, including
  the Bun worker and interrupted streams. Tests check measured coverage, the
  numbered initial diff and row limits, first-turn findings, parallel inspection
  order, stable prompt prefixes, one-time hints, citation refusals,
  compaction before eviction and inspection loops. Tests also cover PR
  rechecks, refused reports withdrawing a finish, reminders for prose
  replies, credentials, OpenCode Go session routing, redirects, budgets
  and cancellation.
- CLI tests run setup, doctor, preview and saved reviews against loopback
  providers. They check base-revision guidance and previously posted findings
  reaching the model. Publication uses a fake GitHub API. Other checks include
  golden files for the terminal renderer (plain and colored, narrow, a real saved review
  without severity, clean, failed), and release updates against a loopback fake
  (checksums, atomic replacement, read-only checks, manual fallbacks and rejected HTTP
  redirects).
- `store/config`, `store/reviews`, `publish/github`: strict parsing, record lifecycle, the log kept beside the record, the summary comment
  created then edited in place (or replaced when it cannot be edited), findings never
  posted twice (only a marker by the publisher's own bot login counts), the bot's own
  findings read back newest first for the next run, pushes during publication, text
  neutralization, golden files for each body.

Golden files live in a `testdata` directory beside the renderer. After an intended
output change run `go test ./src/cli/review ./src/publish/github -update` and review the diff.

`./x smoke` additionally drives the real binary through committed versus dirty input,
new-file inclusion, byte-for-byte index preservation and a missing-base failure.

## CI

The required `ci` check collects the results of three jobs. The `unit` matrix
runs `./x setup` and `./x check` on Linux amd64 (`linux`), Linux arm64
(`linux-arm`) and macOS arm64 (`macos`), then checks that the checkout stayed
clean. The `lint` job runs `./x shell` and `./x unused`. The `audit` job reuses
Aro’s pinned secret scanner for `./x security`, which checks the working tree and
HEAD history with Diffuse’s additional rule and runs govulncheck.

The [guard](../../.github/workflows/guard.yml) workflow runs Aro’s pinned actionlint
and zizmor checks (`workflows`) and the secret scanner over all refs, using the
default rules and reviewed fingerprints in `.github/secrets.allow` (`secrets`).

Any failure, cancellation or skipped job fails the gate. GitHub requires three
exact check names for merges to `main`: `workflows` and `secrets` from guard, and
`ci`. Do not add path filters or a merge
queue that would leave it pending. External actions are pinned by full commit SHA,
workflows are read-only by default and do not persist credentials, and no test uses a
provider secret. Go and Bun setup caches are disabled for CI and release builds.
Run `./x workflows` for local workflow and shell lint. For the additional
permissions and unsafe workflow checks, run
`zizmor --offline --no-progress --min-severity medium .github/workflows`.
There is no container image.

## Repository policy

`main` is the default branch; `v1` is the preserved Python snapshot, and v2 contains no v1
code. Work goes through a `<type>/<slug>` branch and a PR. The server enforces: required
PR, the [required CI checks](#ci), resolved conversations, linear history, squash-only merges, no
force pushes and no branch deletion, with the approval count currently zero. Settings
live on the server and can drift; verify them before relying on them. No merge queue is
configured.

## Terminal design

Use **Diffuse** for the product and a single space in screen titles like
**Diffuse History**. Use lowercase `diffuse` in executable commands, paths,
the compact reviewer label and machine identifiers. In interactive keyboard
hints, use ↵ for Enter and ⇥ for Tab. Keep Esc and Space spelled out.

Keep terminal components in `src/cli/term`. Use the shared Lip Gloss styles for
emphasis, muted details, actions and status. Aro blue marks actions, selections
and activity. Truecolor terminals use the footer wordmark's hover colors from
aro.computer, `#3466D8` by default and `#1B4BC2` on light backgrounds reported
through `COLORFGBG`. Other terminals use the nearest palette blue. Escape
untrusted values with `term.Text` before styling.
Measure and truncate by display cells with `x/ansi`.

Use `Select` or `Search` for an inline Bubble Tea menu. Only confirmed selections
change the caller's data. For background work, call `Working` and stop it before
writing the result or prompting. Activity owns one output line and leaves stdin
alone. Group related steps with `Begin` and `End`. Use `WorkingStep`
inside the group to align the spinner with the results. The live review uses
`Progress` to redraw the header independently of the latest public paragraph
and recent inspections. Keep the view within the terminal dimensions and
escape model text and paths. Update and review hide the cursor once after
prompts and restore it on return. Keep machine-readable output free of
terminal formatting.

## Dependencies and toolchain

The Go module list lives in `go.mod`. `./x check` fails if a module that provides
a built package is not under MIT, BSD, ISC or Apache-2.0.
Use the standard module workflow, review `go.sum` changes and run `go mod tidy`. For a Go
update change `go.mod` and `.go-version` together; `./x check` verifies they agree.

Dependabot groups Go, Bun and GitHub Actions updates into one weekly pull request. Review changes and required checks before merging.

`./x audit` uses actionlint, ShellCheck, govulncheck and Gitleaks from your `PATH`. Advisory scanning needs network access; secret scanning
does not, and its redacted output is not permission to commit credentials.

## The provider table

The API-key and local presets come from the [models.dev](https://models.dev) catalogue (MIT) and
are committed in `src/store/config/table.go`. The table selects the transport, allowed endpoint and
default for each provider, and Diffuse reads it offline. A catalogue refresh in the CLI can't change
an endpoint, protocol or credential source. Only `./x providers` can.

Defaults are mid-priced flagship models chosen by hand, not "the newest": the newest tool calling
model is often the cheapest tier, a free preview or an experiment. The generator checks that each
default still exists and can call tools, and prints newer models to consider. Refresh the snapshot
(`store.Snapshot`) when releasing, and update the defaults in [the provider guide](../providers.md#api-keys).

## The website's docs

aro.computer publishes the guides that [docs/README.md](../README.md) links, in that order, at
`/diffuse/docs`, and [CHANGELOG.md](../../CHANGELOG.md) at `/diffuse/changelog`. Merging a change to
either on `main` runs the [docs](../../.github/workflows/docs.yml) workflow, which asks the site to copy
them. Nothing is edited on the site's side.

- A `## ` heading in docs/README.md starts a group at the next guide it links.
- A guide's first line, `# Title`, is its title. Link to its `## ` sections only.
- A link to any other file in the repository opens it on blob.aro.computer.
- Use no raw HTML in a guide. The site refuses it.
- Keep the changelog to the shape described at its top.

A broken link or section stops the copy, and the site keeps what it had. Contributor notes live in
this folder, which the site doesn't publish.

## Releasing

Releases run as one workflow, [Release](../../.github/workflows/release.yml), the way every Aro
repository's do (see [arocomputer/actions](https://github.com/arocomputer/actions/tree/main/release)).
Tags must be canonical `v0.MINOR.PATCH` (no leading zeroes, suffixes or prereleases), on
`main`. The module path has no `/v2` suffix, so a `v2.x.y` tag would break
`go install …@VERSION`. A move to v1 requires a separate policy and workflow change.

1. The owner chooses the version. From an up-to-date `main`, run
   `scripts/release/release.sh v0.MINOR.PATCH`. It opens a pull request that moves the
   `## Unreleased` notes in [CHANGELOG.md](../../CHANGELOG.md) under a dated heading for the
   version. Review and merge it.
2. Once `ci` passes on the merged commit, run the same command again on `main`. It asks
   Actions to release that exact commit: the tag job checks that main hasn't moved, CI
   passed, the changelog has notes and the tag is new, then tags it as `thearobot` from the
   `Automations` environment. After merging the changelog, use `scripts/release/release.sh --dry-run v0.MINOR.PATCH`
   to check all four archives, the manifest and the formula without tagging.
   A dry run with no matching changelog section stops before opening a PR.
3. The tag starts the workflow again. **validate** checks the tag and runs `./x setup` and
   `./x check`. **build** makes and verifies each archive. **release** waits in the `Release`
   environment for the owner's approval, then writes the SBOM and `SHA256SUMS`, attests
   build provenance for every asset and the SBOM for the archives, and publishes the GitHub
   release with the changelog notes, then commits `Formula/diffuse.rb` to
   [arocomputer/homebrew-tap](https://github.com/arocomputer/homebrew-tap), where the tap's own
   check installs and tests it. **install** downloads the archive on Linux and macOS, checks
   its checksum and attestation, and runs `diffuse version`.

Never move or delete a release tag; fix forward with a new version.

The packager and SBOM generator live in `scripts/release/` so `go test ./...`
and `go vet ./...` cover them. The packager stages each archive in a fresh
temporary directory to keep files from previous builds out of the release.
From the root, `VERSION=v0.1.0 GOOS=linux GOARCH=amd64
scripts/release/package.sh [DIR]` builds one archive in `DIR` (default `dist`)
without publishing. `./x package-check` builds in a temporary directory by default.
To verify an existing archive, set `VERSION`, `DIFFUSE_PACKAGE_DIR` and
`DIFFUSE_PACKAGE_PLATFORM` (for example `linux_amd64`) when running that check.
The release workflow verifies the exact archive before uploading it; local checks
also execute the packaged native binary to verify its version. All targets get content, file mode, GOOS, GOARCH and CGO checks using the
packaged binary’s build metadata.

After building all four archives, run `VERSION=v0.1.0 ./x manifest` with the same
version. Set `DIFFUSE_PACKAGE_DIR` to use a directory other than `dist`. This step
uses `shasum` to write the checksums and does not sign or publish anything.

Release assets are:

- `diffuse_<version>_<os>_<arch>.tar.gz` for `linux/amd64`, `linux/arm64`,
  `darwin/amd64` and `darwin/arm64`. Each contains a directory matching the archive
  stem, with `diffuse`, `LICENSE`, `NOTICE` and `TRADEMARKS.md`. Binaries are built with
  `CGO_ENABLED=0`: the Linux binaries are static and the macOS binaries link only the
  system libraries. They are built with `-trimpath` and stamped using
  `-ldflags "-s -w -X github.com/arocomputer/diffuse/src/cli/manage.version=${VERSION}"`.
- `diffuse.cdx.json`, the CycloneDX SBOM for linked Go modules and the embedded AI client from `go run ./scripts/release/sbom VERSION`.
- `SHA256SUMS`, covering all four archives **and the SBOM**.

Each asset has a build provenance attestation, signed through Sigstore with the release
workflow's GitHub OIDC identity, and each archive an SBOM attestation. Every action stays
pinned by commit SHA. Only the release job has `id-token: write` and can publish; it runs in
the `Release` environment, which only `v0.*` tags can use, waits for the owner's approval and
holds a copy of the bot's token for the tap. Tagging uses the bot's token from `Automations`,
which only `main` can use. Other jobs have only read access.

To verify an archive, download it with `SHA256SUMS`, then check both. The attestation
proves the file came from this repository's release workflow; the checksum that it is the
file the release lists:

```sh
version=v0.1.0                     # the release you're installing
archive="diffuse_${version}_linux_amd64.tar.gz"  # choose your OS and architecture
gh release download "$version" --repo arocomputer/diffuse -p "$archive" -p SHA256SUMS
gh attestation verify "$archive" --repo arocomputer/diffuse \
  --signer-workflow arocomputer/diffuse/.github/workflows/release.yml \
  --source-ref "refs/tags/$version"
grep -F "  $archive" SHA256SUMS | sha256sum --check --strict
```

Stop on any verification failure. After verification, extract the archive and install the
binary in a directory on `PATH`. Keep `LICENSE`, `NOTICE` and `TRADEMARKS.md` with any
redistribution.

```sh
tar -xzf "$archive"
mkdir -p "$HOME/.local/bin"
install -m 755 "${archive%.tar.gz}/diffuse" "$HOME/.local/bin/diffuse"
```

`diffuse update` is an explicit user action and the only time the CLI contacts GitHub
on its own behalf. It checks HTTPS release metadata and the archive checksum, but
**does not verify the attestation** (the CLI has no Sigstore dependency).
Manual verification above authenticates the archive. See [usage](architecture.md#the-updater)
for limits, the loopback-test override and manual-install behavior.

Undecided: a support policy.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Go version or stdlib API error | Install the version in `go.mod`; toolchain switching is disabled |
| Race compiler error | Install a C compiler and enable CGO |
| `git … failed` during capture | Confirm a committed `HEAD`, supported files and a locally available base; diagnostics omit raw Git stderr because it can quote source |
| Symlinked parent, submodule or size error | These fail by design; see [the architecture](architecture.md#capture) |
| Docs check fails | Fix or remove the missing local link destination |
