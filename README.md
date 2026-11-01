# Diffuse v2

A fresh Go foundation for a developer-controlled, self-hosted code reviewer.
The goal is useful codebase-aware review for solo developers and enterprises,
with their choice of agents, supported subscriptions, API keys, or local models.

**Status: early local review implementation; quality not yet evaluated.** The
binary supports `help`, `version`, `init`, `settings`, `review` (with local history) and the `debug capture` diagnostic. The shared backend
prepares disclosure-filtered input, runs a bounded Chat Completions investigation
and validates reports. Reviews are saved locally and can be reopened with
`review show`, `status` and `list`. A PostgreSQL job store for the future server
exists but is not used by the CLI. Agent CLIs (Claude Code, Codex, any command) run in a sandbox as
[agent profiles](docs/agents.md). No HTTP service or GitHub integration exists yet. Offline tests are not evidence of useful model findings.
Licensed under the [Apache License 2.0](LICENSE). The preserved `v1` branch keeps
its original license; v2 contains no v1 code.

## Build and check

Install Go 1.27.3, Git, and a C compiler (race tests need it). The current
reference environment is Linux/POSIX. `v2` is the default branch; `v1` is a preserved snapshot.

```sh
./x check             # docs/pins, formatting, module consistency, vet, race tests
./x build             # bin/diffuse
./x smoke             # built CLI against a disposable local Git fixture
./bin/diffuse help
./bin/diffuse debug capture --base HEAD
./bin/diffuse debug capture --committed --base origin/v2
./x container         # Docker required; native image build and runtime checks
./x integration       # disposable PostgreSQL 17; native tools or Docker
```

Docker is optional for native development. The container is a development
packaging build, not a long-running service. `compose.yaml` starts only an optional
development PostgreSQL instance; see [deployment](docs/deployment.md).

`debug capture` prints a local change manifest, not a review, and calls no provider.
Its default includes staged and unstaged tracked changes relative to HEAD.
Use `--base <revision>` for an explicit comparison and `--include-untracked`
to include non-ignored untracked files. Source quotes in the manifest may be
sensitive: inspect locally before sharing. See [capture constraints](docs/capture.md).
`--committed` reads source from Git objects only and compares HEAD with the
unique merge-base of the selected branch. Dirty source/index content is ignored,
including surrounding context. This still produces input, not an agent review.

## Local review

An execution profile is required once (a model API: `--kind anthropic`, `openai` or an OpenAI-compatible `api` endpoint; or an agent); there is no chosen default or fallback.
To use an agent you already have (Claude Code or Codex, with your own login):

```sh
./bin/diffuse init --kind claude   # or --kind codex
./bin/diffuse login claude
./bin/diffuse review
```

Run `diffuse doctor` to check a profile before reviewing. See [agents](docs/agents.md) for the sandbox and its limits. For a local server
implementing the supported Chat Completions protocol:

```sh
./bin/diffuse init --endpoint http://127.0.0.1:8000/v1/chat/completions --model YOUR_MODEL
./bin/diffuse review
```

For a remote HTTPS endpoint, set `DIFFUSE_API_KEY` through your secret manager or
shell environment, not a key-valued command argument. Running `review` authorizes
disclosure of admitted source to that endpoint. It never launches a shell or
executes repository code; read/search tools see captured copies only. See
[review setup and limits](docs/review.md) before use. Provider compatibility and
review quality require explicit operator validation; no live model run has been
performed as part of the offline checks.

In CI, `diffuse review --publish` posts the review and a check to the pull request with
the job's own token, no server needed ([github](docs/github.md)).

`diffuse review --verify` drops findings a second independent run cannot reproduce, and
`diffuse eval` scores a profile against labelled cases ([evals](docs/evals.md); a small
shared corpus is in [`evals/`](evals/README.md)).

Reviews are saved under `~/.diffuse/reviews`. `diffuse review show` reopens the newest
one for `HEAD`, `review status` reports its state for scripts, and reviewing identical
input again reuses the saved result unless you pass `--rerun`. See
[saved reviews](docs/review.md#saved-reviews).

## Layout

```text
src/
  cli/           command-line application
  github/        publish a review and check to a pull request from CI
  eval/          scoring of findings against labelled cases
  config/        execution profiles in ~/.diffuse/config.toml
  agent/         external agent adapters (Claude Code, Codex, any command)
  home/          the private ~/.diffuse directory and atomic writes
  core/          change identity, report contracts and validation
  workspace/     bounded capture and disclosure
  engine/        shared preparation, investigation and report acceptance
  worker/        durable review execution under leases; HTTP/GitHub still planned
  records/       local review history under ~/.diffuse/reviews
  store/         PostgreSQL job store for the future server
  runner/        bounded model API loop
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

See [architecture decisions](docs/architecture.md), [delivery plan](docs/plan.md), [contributing](CONTRIBUTING.md), and
[repository setup](docs/repository.md).

The [documentation index](docs/README.md) covers development, testing,
configuration, contracts, deployment, security and current implementation status.

Commands and exit codes are in the [CLI reference](docs/cli.md); the direction is in the
[delivery plan](docs/plan.md). `debug capture` is a diagnostic, not the review interface.

## License

Apache-2.0, Copyright 2026 Fischer Hunt (see [LICENSE](LICENSE) and [NOTICE](NOTICE)).
The names and logos are not licensed ([trademarks](TRADEMARKS.md)). Third-party
dependencies carry permissive licenses, which `./x check` verifies.

## Contact

- General inquiries: [contact@aro.computer](mailto:contact@aro.computer)
- Licensing and reuse: [legal@aro.computer](mailto:legal@aro.computer)
- Vulnerabilities: [security@aro.computer](mailto:security@aro.computer), privately
  as described in [the security policy](SECURITY.md)
