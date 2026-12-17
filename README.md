# Diffuse

A code reviewer you run yourself. Diffuse pins the exact change you are about to
push, hands it to the model or agent **you** choose (an API key for any of a dozen
providers, or Claude Code or Codex), and keeps only findings that point at a real changed line and quote
it exactly. No account and no telemetry, and the CLI works without any Diffuse service.

> **Status: early.** The review pipeline works, is tested offline, and Claude Code and
> Codex have each been run over the evaluation corpus once ([evals](docs/evals.md)).
> Nothing is released.

## Quick start

```sh
go install .                           # Go 1.27.5 and Git; puts diffuse in go env GOBIN

diffuse setup                          # pick diffuse (your provider key), Claude Code or Codex
diffuse review --dry-run               # see exactly what would be sent, and to whom
diffuse review                         # review your committed branch work
```

`review --working` reviews uncommitted changes instead. Every review is saved under
`~/.diffuse/reviews`; `diffuse review show` reopens the latest. Running `diffuse review`
before `setup` starts `setup` for you.

Claude Code and Codex run as **Diffuse's own pinned copies**, downloaded and
checksum-verified, with their own sign-in. Your own installed agents are never read or
changed, and Diffuse never touches a subscription token
([subscriptions and credentials](docs/agents.md#subscriptions-and-credentials)).
`diffuse update` explicitly checks GitHub for a newer
Diffuse release and moves installed agent copies to this build's pinned versions.
`diffuse update --check` only reports Diffuse versions. For the `diffuse` reviewer, export
your provider's key (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, ...) first.

For [pull request review](docs/github.md) with `--provider openai`, install
[Bun](https://bun.sh) 1.4.5 on the runner. This preset now uses streamed
Responses with four read-only review tools. The CLI embeds its worker, so
reviewing a PR requires no package install in the checkout.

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
- **Anchored findings only.** A finding must point at an added line and quote it
  verbatim, or the whole report is rejected. An incomplete review is never reported
  as clean.
- **You choose where source goes.** Sensitive files (keys, `.env`, agent
  configuration) are withheld by default, `--dry-run` shows the result, and nothing is
  sent until you run `review`.
- **Agents run contained.** Claude Code and Codex get a read-only copy, a scrubbed
  environment and a bubblewrap sandbox on Linux; the `diffuse` reviewer's shell runs in
  one with no network.
- **The repository can brief the reviewer.** A committed `.diffuse/rules.md`, read
  from the base branch, tells every reviewer the conventions that matter
  ([usage](docs/usage.md#repository-guidance)).

## Documentation

| Read | For |
| --- | --- |
| [Usage](docs/usage.md) | Commands, flags, saved reviews, exit codes |
| [Configuration](docs/configuration.md) | The config file, providers, keys |
| [Agents](docs/agents.md) | Bringing Claude Code, Codex or your own tool; the sandbox |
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
