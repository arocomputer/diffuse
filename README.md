# Diffuse v2

A fresh Go foundation for a developer-controlled, self-hosted code reviewer.
The goal is useful codebase-aware review for solo developers and enterprises,
with their choice of agents, supported subscriptions, API keys, or local models.

**Status: local input capture, not a working reviewer.** The binary supports
`help`, `version`, and `capture`. There is no server, schema, runner, or review
engine yet. The core defines content-bound findings and report validation.
No license has been selected for v2; do not treat this tree as
already licensed open source. V1's license is unchanged.

## Build and check

Install Go 1.27.3, Git, and a C compiler (race tests need it). The current
reference environment is Linux/POSIX. Base new work on `v2`, not default `v1`:

```sh
./x check             # docs/pins, formatting, module consistency, vet, race tests
./x build             # bin/diffuse
./x smoke             # built CLI against a disposable local Git fixture
./bin/diffuse help
./bin/diffuse capture --base HEAD
./x container         # Docker required; native image build and runtime checks
```

Docker is optional for native development. The container is a development
packaging build, not a long-running service. `compose.yaml` starts only an optional
development PostgreSQL instance; see [deployment](docs/deployment.md).

`capture` prints a local change manifest, not a review, and calls no provider.
Its default includes staged and unstaged tracked changes relative to HEAD.
Use `--base <revision>` for an explicit comparison and `--include-untracked`
to include non-ignored untracked files. Source quotes in the manifest may be
sensitive: inspect locally before sharing. See [capture constraints](docs/capture.md).

## Layout

```text
src/
  cli/           command-line application
  core/          change identity, report contracts and validation
  workspace/     bounded local Git/source capture
  engine/        planned: agent adapters, review planning, verification
  server/        planned: API, worker, persistence, GitHub integration
  runner/        planned: isolated external agent execution
```

One Go module, source under `src/`, and no speculative shared framework. Folder
boundaries do not imply separate services. Web UI and wire-protocol packages
can be added when there is an implementation that needs them.

## Product boundaries

- No registration with Aro, license checks, paid plans, or mandatory relay.
- No telemetry or update checks in the application scaffold. Future telemetry
  must be explicit opt-in, off by default, and removable by the operator.
- Model calls and repository data destinations are operator-selected. Supported
  subscription use depends on the provider's terms; a runner is not a loophole.
- Self-hosting is the product, not a restricted edition of a future service.

See [architecture decisions](docs/architecture.md), [v1 preservation](PORTING.md),
[delivery plan](docs/plan.md), [contributing](CONTRIBUTING.md), and
[repository setup](docs/repository.md).

The [documentation index](docs/README.md) covers development, testing,
configuration, contracts, deployment, security and current implementation status.

The intended command experience is described in [CLI direction](docs/cli.md).
`capture` remains a temporary diagnostic; it is not the review product interface.

## Contact

- General inquiries: [contact@aro.computer](mailto:contact@aro.computer)
- Licensing and reuse: [legal@aro.computer](mailto:legal@aro.computer)
- Vulnerabilities: [security@aro.computer](mailto:security@aro.computer), privately
  as described in [the security policy](SECURITY.md)
