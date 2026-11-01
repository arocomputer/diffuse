# Durable execution

Runs a pinned review under a fenced lease. The self-hosted API, queue consumer
and GitHub integration will grow around it as a modular monolith, not one
service per folder. Expose network boundaries only where credentials or
independent deployment require them.

The product is not tied to a hosted service: a solo developer and an enterprise
must be able to run it without registration, entitlements, or a mandatory relay.
`RecordReview` submits a pinned review, acquires and renews its execution lease,
uses the shared engine and persists validated terminal output. Duplicate
deliveries with a stored result reuse it without another model request.
Generation changes and cancellation fence late workers. PostgreSQL
storage/migrations live in `src/store`, not core.

No HTTP listener, daemon, repository fetcher, multi-user authorization or GitHub
publication exists yet. The CLI reaches this package only through the optional
durable mode; that path moves to the server once local review records land.
See [storage](../../docs/storage.md).
