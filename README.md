# Diffuse

A code reviewer you run yourself. Diffuse pins the exact change you are about to
push, hands it to the model or agent **you** choose (an API key for any of a dozen
providers, or Claude Code or Codex), and keeps only findings that point at a real changed line and quote
it exactly. No account, no hosted service, no telemetry.

> **Status: early.** The review pipeline works and is tested offline, but review
> quality has not been measured against a live model yet. Nothing is released.

## Quick start

```sh
./x build                              # Go 1.27.3 and Git; builds bin/diffuse

./bin/diffuse setup                    # pick Claude Code, Codex or a model API; one sign-in
./bin/diffuse review --dry-run         # see exactly what would be sent, and to whom
./bin/diffuse review                   # review your committed branch work
```

`review --working` reviews uncommitted changes instead. Every review is saved under
`~/.diffuse/reviews`; `diffuse review show` reopens the latest. Running `diffuse review`
before `setup` starts `setup` for you.

Claude Code and Codex run as **Diffuse's own pinned copies**, downloaded and
checksum-verified, with their own sign-in. Your own installed agents are never read or
changed ([agents](docs/agents.md)). `diffuse update` moves the copies to the versions this
Diffuse is pinned to. For a model API, export `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` first.

## What it guarantees

- **A pinned change.** Findings are bound to the exact base, head and bytes captured,
  not to whatever the files say later.
- **Anchored findings only.** A finding must point at an added line and quote it
  verbatim, or the whole report is rejected. An incomplete review is never reported
  as clean.
- **You choose where source goes.** Sensitive files (keys, `.env`, agent
  configuration) are withheld by default, `--dry-run` shows the result, and nothing is
  sent until you run `review`.
- **Agents run contained.** Claude Code, Codex and custom commands get a read-only
  copy, a scrubbed environment and a bubblewrap sandbox on Linux.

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

## Not built yet

A local web UI and an MCP server are the next interfaces. Also missing: an outbound
network allowlist for agents, macOS and Windows sandboxing, safe `--resume`,
repository-level review guidance, a hosted or webhook-driven mode, and a first release.

## License

Apache-2.0, Copyright 2026 Fischer Hunt ([LICENSE](LICENSE), [NOTICE](NOTICE)). The
names and logos are not licensed ([trademarks](TRADEMARKS.md)). The preserved `v1`
branch keeps its own license; v2 contains no v1 code. Questions: [contact@aro.computer](mailto:contact@aro.computer);
licensing: [legal@aro.computer](mailto:legal@aro.computer); vulnerabilities: [security@aro.computer](mailto:security@aro.computer)
privately, as in [SECURITY.md](SECURITY.md).
