# Releasing

How a Diffuse release is cut and verified. Nothing here has been released yet: no
tag exists, and the workflow is added separately and has never run.

## Versions and tags

Tags are `v0.MINOR.PATCH` while the interface is unstable. The Go module path has no
`/v2` suffix, so a `v2.x.y` tag would make `go install github.com/arocomputer/diffuse/src/cli@VERSION`
fail; the product's "v2" is a branch name, not a module major version. Move to `v1.0.0`
only when the command line, config file and saved-review format are meant to be stable.

## Artifacts

Static `diffuse` binaries (`CGO_ENABLED=0`, `-trimpath`) for `linux/amd64`,
`linux/arm64`, `darwin/amd64` and `darwin/arm64`, plus `SHA256SUMS`. Each archive
contains `LICENSE`, `NOTICE` and `TRADEMARKS.md`. Windows is not built: capture,
history and the agent sandbox assume a POSIX host.

## Verification

Every artifact has a build-provenance attestation made by the release workflow's
OIDC identity, and the release carries an SBOM. A user verifies a download with
`sha256sum --check SHA256SUMS` and `gh attestation verify FILE --repo arocomputer/diffuse`.
Releases are cut only from reviewed commits on `v2` that passed CI on both native
architectures.

## Not decided

- A container registry and image name (the development image is not a release).
- Support policy and how long old minors receive fixes.
- Package managers (Homebrew tap, distro packages).
- A public documentation site.
