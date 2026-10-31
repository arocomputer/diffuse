# Diffuse v2

A fresh Go foundation for a developer-controlled, self-hosted code reviewer.
The goal is useful codebase-aware review for solo developers and enterprises,
with their choice of agents, supported subscriptions, API keys, or local models.

**Status: infrastructure scaffold, not a working reviewer.** The binary only
supports `help` and `version`. There is no server, schema, runner, or review
engine yet. No license has been selected for v2; do not treat this tree as
already licensed open source. V1's license is unchanged.

## Build and check

Install Go 1.27.3 and a C compiler (race tests need it):

```sh
./x check             # formatting, module consistency, vet, race-enabled tests
./x build             # bin/diffuse
./bin/diffuse help
./x container         # Docker required; native image build and runtime checks
```

Docker is optional for local development. The container is a tested packaging
scaffold, not a long-running service. `compose.yaml` starts only an optional
development PostgreSQL instance; see [deployment](docs/deployment.md).

## Layout

```text
src/
  cmd/diffuse/   application entrypoint
  core/          planned: repository context, diffs, policy, findings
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
[contributing](CONTRIBUTING.md), and [repository setup](docs/repository.md).
