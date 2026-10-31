# Durable orchestration

The self-hosted API, worker, persistence, queue, and GitHub integration belong
here. Use a modular monolith first, not one service per folder. Expose network
boundaries only where credentials or independent deployment require them.

`server` is not `cloud`: a solo developer and an enterprise must be able to run
the same product without registration, entitlements, or a mandatory relay.
`RecordReview` now submits a pinned review, acquires/renews its execution lease,
uses the shared engine, cleans its artifact and persists validated terminal
output. Duplicate completed deliveries reuse the result without another model
request. Generation changes and cancellation fence late workers. PostgreSQL
storage/migrations live in `src/store`, not core.

No HTTP listener, daemon, repository fetcher, multi-user authorization or GitHub
publication exists yet. These are real backend operations consumed by optional
CLI persistence, not a claim that the service is deployable.
See [storage](../../docs/storage.md).
