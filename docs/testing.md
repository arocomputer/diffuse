# Testing and validation

Different checks protect different claims. A successful unit run is not proof
of good model findings, a safe agent sandbox, or a working production service.

## Offline behavior tests

`./x check` runs formatting, local docs/toolchain consistency, module consistency,
vet, and `go test -race -count=1 ./...`. Keep tests beside the package they cover:

- `src/core`: exact change identity, evidence/locations, coverage and outcomes.
- `src/workspace`: captured bytes, dirty edit identity, index preservation,
  committed-context isolation, base discovery/merge ambiguity, hostile
  paths/extensions, limits, cancellation and head-side diff locations.
- `src/workspace` preparation: both-revision exclusions, quote removal, overrides,
  context identity and traversal rejection.
- `src/engine`: real disposable Git input through capture and filtering,
  defensive ownership, excluded coverage and API orchestration.
- `src/runner`: fake HTTP transport protocol tests, tool boundaries, credentials,
  redirects, invalid/truncated results, budgets and cancellation, without sockets.
- `src/cli`: profile validation, terminal escaping, review exit codes, and an
  end-to-end review against a loopback provider stub that checks saved history,
  reuse, `--rerun`, `show`, `status`, `list` and `prune`.
- `src/github` runs against a fake GitHub API: idempotency, the inline-comment fallback,
  stale-head refusal, text neutralization and check conclusions.
- `src/engine` verification and `src/eval` scoring use scripted investigators, no provider.
- `src/config`, `src/records`: precedence and strict parsing; record lifecycle,
  prefix lookup, interrupted-run detection and pruning.
- `scripts`: broken documentation links and toolchain drift.
- `src/store` unit tests: explicit connection policy and migration checksum pins,
  without opening a database. Transaction/worker tests use the integration tag.

Fixtures are synthetic temporary Git repositories without remotes. Unit tests
must not read operator `.env`, call providers, fetch repositories, or connect to databases.
Use focused regressions, not test-count targets or assertions that Git/Go work.

## Documentation and supply chain

`./x docs` uses the standard-library checker in `scripts/`. It checks inline
Markdown destination files and matching Go pins; it does not validate anchors,
external URLs, reference-style links or the truth of prose.

`./x audit` uses installed workflow/shell/secret/advisory tools. CI installs its
own pinned versions. The reachable history scan starts at HEAD, not every local
branch: old reference snapshots must not be conflated with new v2 history.

## Actual container artifact

`./x container` builds the native image and tests it, not a host-installed binary.
The builder runs Go vet/race tests and compilation without network access. The
image intentionally contains Git, CA roots and a non-root user, not agent CLIs.

The runtime check runs as UID 10001 with a read-only root, no network, all
capabilities dropped and `no-new-privileges`. A small writable tmpfs is used for
an entirely synthetic repository. It captures one edit, verifies its source
anchor, and checks that the staged index is byte-for-byte unchanged. No operator repository,
credential directory or Docker socket is mounted. This is a packaging/process
regression test, **not** a validated agent sandbox.

The image's Go source tests do not include repository documentation tooling;
that tooling runs separately in the host CI check job. Native CI jobs cover
Linux amd64 and arm64; cross-compilation alone would not validate native/runtime
dependencies. If Docker is unavailable locally, report that fact and require
CI validation on the exact revision before merging relevant changes.

## Database-image check versus integration suite

CI starts the optional PostgreSQL image with an isolated project/volume and
checks `SELECT 1`, then removes only that job's disposable data. It validates
image startup, not a schema, query or application store.

`./x integration` separately creates a socket-only, owned PostgreSQL 17 cluster
and runs real migration/store/worker tests under the race detector. It checks
idempotency, concurrent claims/submissions, leases, expiry, supersession,
cancellation and durable validated results. HTTP transport is fake, not a live
provider. Native PostgreSQL
tools or a dedicated Docker target are required;
missing infrastructure fails rather than skips. Both native CI architecture jobs
run the same command. No operator DSN, `.env` or existing database is used. See
[storage](storage.md).

## Review-quality evaluations

There is no evaluation dataset or live scoring harness in the repository.
The API investigation is implemented but has not undergone live quality validation.
Evaluate locally with operator-selected labelled changes;
keep private source and expected answers outside the reviewer workspace and
version control. Future provider runs must be explicit and operator-authorized,
kept separate from offline CI. Record complete execution profiles and assess
actionable failures, misses, noise, duplicates, incomplete runs, latency and
available usage. A future `./x evals` is a proposal, not an available command.

## Local binary smoke test

`./x smoke` builds the actual CLI and runs `scripts/smoke.sh` against disposable
input, without Docker. It checks committed versus dirty/staged bytes, explicit untracked
inclusion, byte-for-byte index preservation, and a missing-base failure with no
success JSON. The script uses a clean Git environment and private temporary
files, cleans them up on exit, and does not read operator credentials or call
models. CI uses the same script for native and container execution; container
mode additionally checks runtime UID and CA roots. This is not a quality score.

## CI gate

The required `v2-ci` check depends on check, security and both native container
jobs; failure, cancellation or skipping any required job fails the aggregate.
Workflow files do not enforce repository protection by themselves. Do not add
job/path filters or merge-queue configuration that silently defeats the gate.
