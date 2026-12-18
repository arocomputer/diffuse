# Diffuse

Diffuse is a read-only code review harness for pull requests and local changes.
It follows a diff into callers and tests, checks findings against the captured
source and reports concrete regressions on the changed lines. You choose the
model endpoint. The CLI needs no Diffuse service and sends no telemetry.

**Pre-release.** Offline tests exercise streamed reviews and GitHub publication.
The [live evaluation](docs/evals.md) uses synthetic changes. Delivery to a real PR still needs verification.

## Quick start

Install Go 1.27.5, Git and [Bun](https://bun.sh) 1.4.5. Put Bun in a trusted
absolute directory on `PATH`. From a trusted checkout, run the following.

```sh
go install .
diffuse setup                          # choose a provider and model
diffuse doctor                         # check configuration without a model call
diffuse review --dry-run --base main   # inspect the change and destination
diffuse review --base main             # review committed work
diffuse review --working               # review uncommitted changes
diffuse review show                    # reopen the latest review for HEAD
diffuse review show --format markdown  # render it as Markdown offline
```

Export the key named by setup before reviewing. A loopback server can run without
a key. All three [provider protocols](docs/configuration.md#provider-protocols)
require streaming and tool calls. The CLI embeds the TypeScript worker. The
[CI job](docs/github.md) needs Bun and no package install in the reviewed source.

## Install after the first release (proposed)

**Nothing has been released. These commands become available only after the first
release is published.** Today, install from a checkout with `go install .` as above.

For an archive, choose a published `v0.MINOR.PATCH` and `linux` or `darwin`, with
`amd64` or `arm64`. This example assumes a future `v0.1.0` on Linux amd64:

```sh
version=v0.1.0
archive="diffuse_${version}_linux_amd64.tar.gz"
base="https://github.com/arocomputer/diffuse/releases/download/${version}"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/$archive"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/SHA256SUMS"
grep -F "  $archive" SHA256SUMS | sha256sum --check --strict
# Verify the manifest's cosign signature before extracting; see Development below.
tar -xzf "$archive"
mkdir -p "$HOME/.local/bin"
install -m 755 "${archive%.tar.gz}/diffuse" "$HOME/.local/bin/diffuse"
```

See [release verification](docs/development.md#releasing) for exact cosign commands.
Keep the archive's `LICENSE`, `NOTICE` and `TRADEMARKS.md` when redistributing it.
With the Go version in `go.mod`, the proposed alternative is:

```sh
mkdir -p "$HOME/.local/bin"
GOBIN="$HOME/.local/bin" go install github.com/arocomputer/diffuse@v0.1.0
```

Both methods need `$HOME/.local/bin` on `PATH`. Go installs and package-manager
installs use manual updates; a writable archive installation can update itself.

## What it guarantees

- **A pinned change.** Findings are bound to the exact base, head and bytes captured,
  not to whatever the files say later.
- **Anchored findings only.** A finding must quote an addition or removal
  verbatim, or the whole report is rejected. An incomplete review is never reported
  as clean.
- **You choose where source goes.** Sensitive files (keys, `.env`, agent
  configuration) are withheld by default, `--dry-run` shows the result, and nothing is
  sent until you run `review`.
- **Read-only tools.** The model can read, search and diff admitted source,
  report findings, recheck earlier PR comments and finish. It cannot run repository code.
- **The repository can brief the reviewer.** A committed `.diffuse/rules.md`, read
  from the base branch, tells every reviewer the conventions that matter
  ([usage](docs/usage.md#repository-guidance)).

## Documentation

| Read | For |
| --- | --- |
| [Usage](docs/usage.md) | Commands, flags, saved reviews, exit codes |
| [Configuration](docs/configuration.md) | The config file, providers, keys |
| [Review harness](docs/harness.md) | What a useful review should catch and how the tools work |
| [How it works](docs/how-it-works.md) | Capture, disclosure, validation, limits, security model |
| [Pull requests in CI](docs/github.md) | `review --publish` from a CI job |
| [Evaluating quality](docs/evals.md) | `./x evals` and the shared corpus |
| [Development](docs/development.md) | Build, test, CI, release process |
| [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) | Workflow and reporting |

## What is next

The plan, in order and with what is built and what is not, is in [ROADMAP](ROADMAP.md).

## License

Apache-2.0, Copyright 2026 Fischer Hunt ([LICENSE](LICENSE), [NOTICE](NOTICE)). The
names and logos are not licensed ([trademarks](TRADEMARKS.md)). The preserved `v1`
branch keeps its own license; v2 contains no v1 code. Questions: [contact@aro.computer](mailto:contact@aro.computer);
licensing: [legal@aro.computer](mailto:legal@aro.computer); vulnerabilities: [security@aro.computer](mailto:security@aro.computer)
privately, as in [SECURITY.md](SECURITY.md).
