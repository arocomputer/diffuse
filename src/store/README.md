# PostgreSQL store

An operator-owned PostgreSQL 17 database persists pinned review input, execution
profiles, exclusions, leased attempts and validated results. Credentials and full
source trees are not stored. Anchors/findings still contain confidential source.

Apply `Migrate` explicitly; opening a connection never changes schema. Migrations
are append-only with embedded SHA-256 checksums and a transactional ledger/lock.
Use `Submit`, `Claim`, `Renew`, `Finish`, `Get` and `Cancel` through trusted backend
code. Neither queue handles nor direct database access are a multi-user API.

Unit tests have no database. `./x integration` creates an owned socket-only
PostgreSQL 17 cluster and tests real transactions, concurrency and worker execution
with fake provider transport. See [storage](../../docs/storage.md).
