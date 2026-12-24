# Working on Diffuse v2

Diffuse v2 uses Go for a self-hosted, operator-controlled reviewer.
Implemented: capture and disclosure filtering, one review harness with five core tools, rechecks, optional browser reproduction and verification,
three streaming model protocols, report validation, provider configuration,
local review history, automatic reviews on an approved machine and CI publishing.
Licensed under Apache-2.0 (Copyright 2026 Fischer Hunt).

## Start here

- [README.md](README.md): current capabilities and quick start.
- [docs/reviews.md](docs/reviews.md), [docs/providers.md](docs/providers.md),
  [docs/contributing/architecture.md](docs/contributing/architecture.md): the product, as built.
- [docs/contributing/development.md](docs/contributing/development.md): commands, tests, CI, releasing.
- [src/README.md](src/README.md): where everything lives and what may import what.

## Where things live

| Task | Start here |
| --- | --- |
| Configure a provider | `src/store/config/` and `src/harness/client.go` |
| Change the first model message | `src/harness/brief.go` |
| Change the review loop | `src/harness/review.go` |
| Change how a turn is sent or replayed | `src/harness/provider.go`, `transport.go` and `history.go` |
| Change how the Claude provider runs | `src/harness/agent.go` |
| Change review tools | `src/harness/tools/` |
| Drive a disposable test site | [browser guide](docs/browser.md) and `src/harness/tools/browser.go` |
| Publish findings on a PR | `src/publish/github/` |
| Run automatic reviews on a machine | `src/runner/`, `src/cli/service/` and the [machine guide](docs/machine.md) |
| Change the GitHub App endpoints | `src/services/` and [Worker operations](docs/contributing/github.md#worker-operations) |

Keep application code under `src/`; CLI code belongs in `src/cli/`, and the root
`main.go` only calls it (so `go install` names the program `diffuse`). Keep the report
contract in `engine/report` independent of I/O and provider types. Capture/Git/filesystem
work belongs in `engine/capture`. Introduce packages and interfaces for concrete
responsibilities, not speculative frameworks.
Prefer short, lowercase, single-word filenames when their purpose stays clear;
use matching `_test.go` names for Go tests. Keep descriptive idiomatic Go
identifiers rather than shortening multiword names into ambiguous abbreviations.

## Working rules

- Preserve unrelated edits and untracked files. Never reset, stash, discard,
  force-push, or remove broad paths to make a check pass.
- Work on `<type>/<slug>` branches targeting `dev`. Do not push implementation
  changes directly to `v1` or `dev`. Every published change goes through a PR.
- Do not commit or publish unless the user asks. Stage explicit changed paths;
  never use `git add .` or `git add -A`. Never bypass hooks or branch protection.
- V2 is Apache-2.0. Do not copy or translate v1 implementation (a different
  license), and do not add dependencies whose license is not permissive;
  `./x check` enforces the allowed set.
- Keep solutions small. Do not add dependencies, services, configuration layers,
  an SDK, or public extension contracts without a concrete need.
- Document public contracts and non-obvious constraints or reasons. Omit comments
  that restate clear code. Update affected comments and docs alongside code;
  label proposed commands and unfinished controls explicitly.
- Write roadmaps in Diffuse's own terms, without competitor comparisons or
  promotional links. Preserve required attribution and license notices.
- Use current contacts: `security@aro.computer` for vulnerabilities,
  `legal@aro.computer` for licensing, and `contact@aro.computer` for general
  inquiries. Do not rewrite archived license notices as a branding cleanup.
- Do not copy or translate v1 code; it is a historical snapshot, not a reference.
  Guard against a failure category by deriving the check from the requirement.
- Do not recreate removed features just to preserve old tests.

## Required checks

`go.mod` is authoritative and `.go-version` must match it (there is no container
image). Git, a C compiler, and Linux/POSIX filesystem support are required
for the current capture/race tests. Install the Bun version in `.bun-version` and run
`./x setup` before checking. It runs `bun install --frozen-lockfile --ignore-scripts` and
installs the pre-commit and pre-push hooks with Husky. Only the GitHub App endpoints in
`src/services` need Bun; `./x go` runs every other check without it.
`./x help` lists commands.

```sh
./x check           # ./x go and ./x services
./x go              # docs/pins, formatting, module consistency, vet, race tests, smoke
./x package-check   # native release archive and SBOM tests, without publishing
./x smoke           # the built program against disposable local Git input
./x docs            # local Markdown file links and toolchain pin consistency
./x audit           # installed audit tools; advisory lookup uses the network
```

`./x fmt` writes Go formatting; `./x fmt --check` does not. Do not reformat
unrelated code. Run check (including smoke) after code changes and docs after documentation changes.
Report missing infrastructure; never claim an unexecuted or skipped check passed.
See [development](docs/contributing/development.md) for what the checks do and do not prove.

## Security and test boundaries

- Never expose secrets. Do not read operator `.env`/credential files for tests.
  Capture tests use their own disposable, remote-free local repositories.
- Unit tests use no network, database, provider account or model calls. Keep
  expected answers out of the reviewing agent's prompt and workspace.
- Repository data and agent results are untrusted. Do not execute repository
  hooks, filters, plugins, build scripts or arbitrary shell to inspect source.
- Bind findings to the full captured identity, not HEAD alone. Fail unsupported
  or over-limit capture explicitly; do not silently manufacture complete coverage.
- Capture is not a sandbox, a secret detector, or an atomic filesystem snapshot.
  Keep these limitations visible; use shared disclosure preparation before agents.
- Keep provider credentials away from the control plane and SCM/database/operator
  credentials away from agent sessions. Never mount a Docker socket for an agent.
- Local reviews work without a Diffuse service or telemetry. Never silently switch
  providers. Only machine verification and automatic reviews contact the
  shared bot from the CLI. The only hosted component is the GitHub App
  service at `api.aro.computer/diffuse` (signed webhook acknowledgements, setup
  redirects and the [token exchange](docs/contributing/github.md#optional-diffuse-github-app)).
  Keep source code, findings, model keys, agent sign-ins and SCM tokens
  out of the service. The only exception is the short-lived,
  repository-scoped installation token it mints.

## Infrastructure changes

Keep workflow actions pinned by commit SHA. Local checks and CI must use
the same `./x` commands. Keep the required check names `workflows`, `secrets`
and `ci`. The aggregate must fail closed when
required jobs fail, cancel or skip.
Dev's ruleset is `.github/rulesets/dev.json`: change it on GitHub too, then run
`sh .github/rulesets/check.sh`. Do not add path filters that leave required
checks pending, or a merge queue without `merge_group` support.

Releases follow [releasing](docs/contributing/development.md#releasing). Merging the pull request the
release workflow opens is the release. Never choose a version, run that workflow or merge its
pull request on your own: ask the owner which version to release and wait for their go-ahead.
Never push a release tag or publish by hand.

## Issues

- A bug report includes the revision, OS and architecture, command, minimal synthetic reproduction and sanitized output. Never include secrets, `.env` files, credentials, complete capture manifests or private code.
- A feature discussion says what review workflow or requirement Diffuse should support and what a useful result would look like.
- Report vulnerabilities privately as [SECURITY.md](SECURITY.md) says.

## Skills

Skills live in `.agents/skills/`, one `SKILL.md` each, with any scripts beside it. Codex, OpenCode, Pi and Cursor read that folder. Claude Code reads only `.claude/skills`, which this repository does not keep. `CLAUDE.md` links to this file.

Project skills:

| Skill | Mode | Use |
| --- | --- | --- |
| [check](.agents/skills/check/SKILL.md) | Explicit | Run the checks and fix what they find |
| [review](.agents/skills/review/SKILL.md) | Explicit | Review the current change before a pull request |
| [learn](.agents/skills/learn/SKILL.md) | Explicit | Move non-obvious session findings into `AGENTS.md` |
| [develop](.agents/skills/develop/SKILL.md) | Model | Run, debug or change capture, the harness, CLI, runner, publishing or Worker |
| [tests](.agents/skills/tests/SKILL.md) | Model | Write and fix unit, CLI, service and golden-file tests |
| [release](.agents/skills/release/SKILL.md) | Model | Changelog and release rules |

Run explicit-only skills by name: `$name` in Codex, `@name` in OpenCode, `/skill:name` in Pi. Model skills are offered when the description matches.

Shared skills are copies pinned in `.agents/skills.json`: `writing`, `decomment` and `unslop` come from [arocomputer/plugins](https://github.com/arocomputer/plugins). `unslop` is based on pstack's unslop by Lauren Tan, under the MIT License. Don't edit shared copies here. Change a skill in its source; the weekly `skills` workflow opens a pull request with the new version, and CI fails when a copy differs from its pin.

## Decomment

What the `decomment` skill needs to know about this repository.

- **What we can't change:** Go, Bun, Git, OS sandboxes, provider protocols and GitHub.
- **Checks:** `./x check`, `./x smoke` and `./x docs`.
