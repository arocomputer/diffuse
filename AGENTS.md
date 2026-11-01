# Working on Diffuse v2

Diffuse v2 is a Go codebase for a self-hosted, operator-controlled reviewer.
Implemented today: capture, disclosure-filtered private preparation, bounded
Chat Completions investigation, report validation, user profiles, local review
history and a PostgreSQL fenced job store for the future server. Agent CLI adapters (Claude Code, Codex, command) run sandboxed. Model quality
is not evaluated; no HTTP service, GitHub integration or SDK exists yet.
Licensed under Apache-2.0 (Copyright 2026 Fischer Hunt).

## Start here

- [README.md](README.md): current capabilities and quick start.
- [docs/README.md](docs/README.md): documentation map and implementation status.
- [docs/architecture.md](docs/architecture.md): boundaries and design decisions.
- [docs/plan.md](docs/plan.md): proposed delivery order, not shipped promises.

Keep application code under `src/`; CLI code belongs in `src/cli/`. Keep `core`
independent of I/O and provider types. Capture/Git/filesystem work belongs in
`workspace`. Introduce packages and interfaces for concrete responsibilities,
not speculative frameworks. Planned folders are not deployed services.
Prefer short, lowercase, single-word filenames when their purpose stays clear;
use matching `_test.go` names for Go tests. Keep descriptive idiomatic Go
identifiers rather than shortening multiword names into ambiguous abbreviations.

## Working rules

- Preserve unrelated edits and untracked files. Never reset, stash, discard,
  force-push, or remove broad paths to make a check pass.
- Work on `<type>/<slug>` branches targeting `v2`. Do not push implementation
  changes directly to `v1` or `v2`. Every published change goes through a PR.
- Do not commit or publish unless the user asks. Stage explicit changed paths;
  never use `git add .` or `git add -A`. Never bypass hooks or branch protection.
- V2 is Apache-2.0. Do not copy or translate v1 implementation (a different
  license), and do not add dependencies whose license is not permissive;
  `./x check` enforces the allowed set. Sign off commits (`git commit -s`).
- Keep solutions small. Do not add dependencies, services, configuration layers,
  an SDK, or public extension contracts without a concrete need.
- Comment APIs and non-obvious contracts concisely. Update docs alongside code;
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

`go.mod` is authoritative. `.go-version` and the digest-pinned Go builder must
match it. Git, a C compiler, and Linux/POSIX filesystem support are required
for the current capture/race tests. `./x help` lists commands.

```sh
./x check           # docs/pins, formatting, module consistency, vet, race tests
./x build           # bin/diffuse
./x smoke           # built CLI against disposable local Git input; no Docker
./x docs            # local Markdown file links and toolchain pin consistency
./x audit           # installed audit tools; advisory lookup uses the network
./x integration     # disposable PostgreSQL 17; native binaries or Docker
./x container       # native image build and constrained capture test; Docker
```

`./x fmt` writes Go formatting; `./x fmt --check` does not. Do not reformat
unrelated code. Run check/build/smoke after code changes, docs after documentation
changes, and container for packaging, dependencies, process or filesystem work.
Report missing infrastructure; never claim an unexecuted or skipped check passed.
See [testing](docs/testing.md) for the difference between unit, container,
database integration and model-quality validation. Run integration for store or
durable-worker changes; unit checks intentionally exclude database tests.

## Security and test boundaries

- Never expose secrets. Do not read operator `.env`/credential files for tests.
  Capture tests use their own disposable, remote-free local repositories.
- Unit tests use no network, database, provider account or model calls. Evaluation
  labels must never enter the reviewing agent's prompt or workspace.
- Repository data and agent results are untrusted. Do not execute repository
  hooks, filters, plugins, build scripts or arbitrary shell to inspect source.
- Bind findings to the full captured identity, not HEAD alone. Fail unsupported
  or over-limit capture explicitly; do not silently manufacture complete coverage.
- Capture is not a sandbox, a secret detector, or an atomic filesystem snapshot.
  Keep these limitations visible; use shared disclosure preparation before agents.
- Keep provider credentials away from the control plane and SCM/database/operator
  credentials away from agent sessions. Never mount a Docker socket for an agent.
- No entitlement gateway, mandatory relay, phone-home or silent provider fallback.

## Infrastructure changes

Keep workflow actions and container bases pinned. Local checks and CI must use
the same `./x` commands. Preserve the `v2-ci` aggregate check and fail closed when
required jobs fail, cancel or skip. Do not add path filters that leave required
checks pending, or a merge queue without `merge_group` support.

The store has checksummed, append-only migrations and disposable PostgreSQL tests.
Never change an applied migration; append a new one. Do not copy v1's frozen
schema or add no-op migrations as scaffolding. Do not
publish a release until artifact identity and the policy in
[releasing](docs/releasing.md) are agreed.
