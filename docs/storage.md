# Server job store

PostgreSQL 17 backs the future review **server**: durable jobs, generations,
fenced leases and validated results for webhook-driven work. The `diffuse` CLI
does not use it: local review history is files under `~/.diffuse/reviews` (see
[review](review.md#saved-reviews)). No HTTP API, background daemon, SCM
acquisition, GitHub publication or multi-user authorization exists yet, and no
command applies these migrations today; the store is exercised by `./x integration`.

## Operator setup (future server)

Use a dedicated v2 database/role, never v1 or an unrelated application database.
Provide the connection URL through your secret manager/environment, not
arguments, tracked files or tests. Its format is a PostgreSQL URL with explicit
user, host, database and optional password. TLS defaults to system-root hostname
verification. Only Unix sockets and literal loopback IPs may use
`?sslmode=disable`. Unix sockets use `?host=/absolute/socket&sslmode=disable`
with no URL host. Other query options, client-key files and ambient `PGSERVICE`
are unsupported; passfiles and environment-derived credentials are not used.

Durable work needs a stable operator-defined scope and an idempotency key. A scope
names a review stream, not an authorization boundary.

## Transaction and execution contracts

- Read `Generation(scope)` before capture/upstream freshness verification.
  `Submit` uses compare-and-swap: concurrent submissions from one generation
  cannot both advance it.
- `(scope, job key)` deduplicates delivery. Identical input/profile returns the
  same job; changed input with the same key conflicts. Completed duplicates use
  saved results and original statistics without another provider request.
- New generations supersede queued/running work and revoke leases. Terminal
  historical reports remain readable and are marked superseded.
- `Claim` uses `SKIP LOCKED` row locks. Each attempt gets a fresh opaque token and
  database-clock expiry. `Renew` cannot revive an expired/cancelled/obsolete lease.
- `Finish` validates input identity, evidence, coverage, profile and exclusions,
  then fences completion against the current generation/attempt. Retrying the
  exact same successful result/token is idempotent; a different result cannot
  overwrite it.
- Cancellation writes a terminal cancelled report and revokes authority. Late
  results cannot overwrite it, even before the next worker heartbeat.

`worker.RecordReview` consumes preparation, renews its 30-second lease every ten
seconds, executes the shared engine and persists output.
Renewal failure cancels investigation. The CLI allows one attempt by default,
avoiding automatic repeat calls after uncertain process failure. The store can
accept explicit attempt limits from one to ten for future workers. Expired
attempts can be reclaimed only within that limit. Exhausted leases become failed
reports during claim recovery (up to 100 per call). Read-only status exposes
`lease_expired` before recovery without mutating work.

A crash retry can repeat already charged provider work. Leases fence results;
they do **not** guarantee exactly-once model execution. No transcript checkpoint
or `--resume` exists: another attempt starts over. After uncertain submission,
reuse the same key; after uncertain completion, retry only the identical result
and token or inspect status. Never blindly invent a new key.

Generation counters do not establish SCM freshness. A future webhook path must
verify upstream revision and authorization before submit and recheck supersession
around publication. There is no exactly-once GitHub publication/continuity claim.

## Stored data and migrations

Stored records include captured request anchors/identity, credential-free profile,
exclusions, attempts, results and timestamps, not full source trees, raw model
transcripts or provider/database credentials. Anchors/findings are confidential
source: protect database roles and backups. Retention/pruning, backup/recovery
commands and team authorization are not implemented.

`src/store/migrations/001.sql` is an original scopes/jobs schema. Embedded SHA-256
sidecars and a transactional advisory-lock ledger detect changed, gapped or unknown
newer versions. Append migrations; never rewrite an applied file. There is no
rollback tool: plan backups and forward repairs before production use.

## Real integration tests

`./x integration` creates a private socket-only PostgreSQL 17 cluster, runs
race-enabled tests and removes only owned data. It never accepts an operator DSN
or loads `.env`. Real transactions cover concurrency, idempotency, lease recovery,
cancellation, supersession, validation and shared worker execution with fake HTTP
transport. No provider account is used.
An additional end-to-end test runs the built CLI through migration, durable
review, status, show and duplicate replay against a synthetic loopback HTTP
provider. Only that disposable stub and the private database socket are contacted.

Native PostgreSQL 17 binaries are used when available. Private installations can
set `DIFFUSE_TEST_PG_BINDIR` and optionally `DIFFUSE_TEST_PG_SHAREDIR`. Otherwise
Docker runs compiled tests as UID 10001 with no network, dropped capabilities,
read-only root and private tmpfs. Missing infrastructure fails explicitly. This
is separate from unit tests and the development database-image startup check.
