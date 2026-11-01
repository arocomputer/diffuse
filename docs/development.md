# Development

## Prerequisites

- Go **1.27.3**, Git, and a C compiler. `go.mod` is authoritative; the version
  file and container builder must match it. `./x` sets `GOTOOLCHAIN=local`, so
  an old installation fails rather than silently downloading another compiler.
- Linux/POSIX filesystem support for current capture. Native amd64 and arm64
  Linux builds run in CI. Other platforms are not yet a tested support promise.
- Docker Engine with BuildKit for the container check. Docker is not required for
  the native CLI or offline test suite.

No provider credentials, `.env`, database or model calls are needed for native
development. See [configuration](configuration.md).

## Checkout and commands

Base work on `v2`, the default branch; `v1` is a preserved snapshot.
See [contributing](../CONTRIBUTING.md) for the branch and PR workflow.

| Command | Behavior |
| --- | --- |
| `./x` / `./x check` | Formatting check, docs/pins check, module tidy diff, vet, race-enabled uncached tests |
| `./x docs` | Inline Markdown local-file links and shared Go version pins, with no URL fetching |
| `./x lint` | Go formatting check, module tidy diff and vet |
| `./x test -run TestDirtyEditsChangeIdentityWithoutChangingHead` | Race-enabled tests; arguments forwarded after `./...` |
| `./x fmt --check` | Check formatting without writes |
| `./x fmt` | Rewrite Go formatting under `src/` and `scripts/` |
| `./x build` | Build `bin/diffuse` from `src/cli`, without installing globally |
| `./x evals [flags] [DIR]` | Score a profile against labelled cases; sends their source to the provider, never part of `check` |
| `./x smoke` | Build and test the binary against a disposable local repository; no Docker or model |
| `./x audit` | Workflow/shell lint, advisory scan and secret scans; needs installed tools |
| `./x container` | Build image and run a constrained synthetic capture against that artifact |
| `./x help` | Command usage |

Except for test arguments and `fmt --check`, extra arguments are rejected.
Checks/builds write normal Go caches and build artifacts, but do not rewrite
application source. The check script does not load an operator `.env`.

```sh
./x check
./x build
./bin/diffuse help
./bin/diffuse review --dry-run --working
```

`review --dry-run` can quote sensitive source. Inspect output before sharing; it is not
a secret detector.

## Container

`./x container` needs Docker Engine. It builds the image (running Go tests in the
builder, with networking disabled) and checks the CLI under non-root, read-only,
no-network runtime constraints: Git and CA roots are present, a synthetic edit is
captured in a tmpfs repository, an anchor validates, and the index is left unstaged.
CI does this on native Linux amd64 and arm64. Use `./x smoke` for the same CLI
behavior natively when Docker is unavailable; it does not prove the container
restrictions. There is no service to start: no listening port, health endpoint or
agent container. Docker is a packaging option, not the agent sandbox, and agent
credentials must never enter the build context. Base image digests are pinned;
later apt downloads are not bit-for-bit reproducible.

```sh
docker build --tag diffuse:dev .
docker run --rm --read-only --network none --cap-drop ALL \
  --security-opt no-new-privileges:true diffuse:dev help
```

## Audit tools

CI installs pinned versions; `./x audit` checks the tools already on your PATH
and does not install or upgrade anything. Current CI versions:

```sh
GOTOOLCHAIN=local go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
GOTOOLCHAIN=local go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
```

Also install ShellCheck and Gitleaks (CI uses Gitleaks 8.30.1, with the download
checksum pinned in the workflow). Add your Go binary directory to PATH if
necessary. Advisory scanning needs network access; secret scanning and local
documentation checks do not. Secret scan output is redacted, but do not rely
on a scanner as permission to commit credentials.

## Dependency and toolchain changes

Use the standard Go module workflow. Review direct/transitive changes and
checksums, run `go mod tidy`, then check/build/audit/container. On the first
module dependency update, retain `go.sum` in the Docker context and download
dependencies in the separate network-enabled builder step. Compilation/tests
should remain network-disabled. Never put credentials in build args or layers.

For a Go update, change `go.mod`, `.go-version`, and the builder image tag/digest
together. Verify a digest supports both CI architectures. Review runtime Git,
CA certificates and system package requirements rather than promising a static
standalone binary. Base digests do not freeze later apt downloads.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Go version/stdlib API error | Install the version in `go.mod`; automatic toolchain switching is disabled |
| Race compiler error | Install a C compiler and enable CGO for the test environment |
| `git ... failed` during capture | Confirm a committed HEAD, supported index/files and locally available base; diagnostics intentionally omit raw source-bearing Git stderr |
| Symlink/submodule/size error | See explicit [capture limits](capture.md); there is no silent fallback |
| Docker command unavailable | Native checks still work; report container validation as unavailable, not passed |
| Documentation check fails | Fix or remove the missing local destination; proposed flags do not need fake implementation pages |
