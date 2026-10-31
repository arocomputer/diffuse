# Server (planned)

The self-hosted API, worker, persistence, queue, and GitHub integration belong
here. Use a modular monolith first, not one service per folder. Expose network
boundaries only where credentials or independent deployment require them.

`server` is not `cloud`: a solo developer and an enterprise must be able to run
the same product without registration, entitlements, or a mandatory relay.
No server, schema, or queue is implemented yet.
