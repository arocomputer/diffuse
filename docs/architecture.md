# V2 foundation decisions

## Product

Build the independently operable reviewer first. Solo developers and
enterprises get the same capabilities. No hosted account, plan, license check,
or Aro endpoint is required. Future hosting must not become a hidden dependency
of the self-hosted path. Licensing is not decided yet.

## Language and layout

Go is the chosen backend language because the application orchestrates Git,
HTTP, persistence, indexing and external agent processes. Its operational
footprint and concurrency model fit a self-hosted service. Language selection
does not establish review quality; do not make performance or delivery-time
claims without measurements.

Use one module with packages under `src/`: `cli`, `core`, `workspace`,
`engine`, `server`, and `runner`. Do not create a `cloud` package, separate SDK, public
wire protocol, or fleet of microservices before a concrete use needs them.
Separate execution processes when credentials require it; directory names
alone do not establish isolation.

| Package | Current responsibility | Allowed direction |
| --- | --- | --- |
| `cli` | Process entry/arguments, cancellation, JSON manifest output | Calls workspace; no Git parsing or review domain logic |
| `workspace` | Git reads, confined source capture, diff anchors and content identity | Uses core; no CLI/server/provider dependency |
| `core` | Report/input types and pure validation | Standard library only; no filesystem, network, storage or subprocesses |
| `engine`, `runner`, `server` | Planned responsibilities documented in their READMEs | No implementations or stable extension APIs yet |
| `scripts` | Repository docs/pins and runtime artifact checks | Development tooling, not application imports |

## Current capture data flow

```text
CLI flags + cancellation
  → workspace: resolve local base/head, enumerate index-selected paths
  → copy bounded working bytes and base blobs
  → derive added-line anchors from captured temporary bytes
  → compute full change identity and return owned source maps
  → CLI JSON manifest (request only; source quotes are still sensitive)
```

`core.ValidateReport` is a separate pure operation for future agent output; the
capture command neither invokes it on a model result nor produces a review.
No durable state, provider calls, background worker or server participates.
See [contracts](contracts.md) and [capture](capture.md) for exact guarantees.

## Deployment

Native development and containers are both supported build paths for the CLI
and capture path. A static, dependency-free reviewer is **not** promised: Git is an
external executable, and native parser bindings may require CGO and libc.

The Docker build uses a full Go/C toolchain and a smaller Debian runtime with
Git and CA certificates, running as UID 10001. It does not carry Node, vendor
CLIs, credentials, a database, or a Docker socket. Server and runner packaging
will be split when the execution boundary is implemented. Neither the image
nor the CLI currently starts a service.

Base image digests pin the starting filesystem, **not** the result of unpinned
Debian package downloads. This is a development build, not a claim of bitwise
reproducibility. Release work must inventory runtime packages and attest the
built artifacts. CI builds/tests each architecture natively rather than
pretending that cross-compilation validates a CGO runtime.

## Persistence

PostgreSQL 17 is the development database candidate. No pgvector, broker,
Redis, SQL driver, migration tool, or dual SQLite/Postgres adapter is installed
yet. Choose the queue and minimum schema with the first durable workflow. Do
not add organization billing/tenancy machinery for an unrelated SaaS design.
Enterprise access control still needs an explicit design before multi-user
network exposure.

## Agents and quality

Choose the initial agent using measured review quality, latency, consumption
and reliability, subject to the operator's available credentials. Do not infer
the code author's agent to automatically select its opposite. V1 implemented
provenance routing as well as a separate verifier; neither is a v2 prerequisite.
The operator retains the explicit choice; there is no automatic routing yet.

An agent is replaceable execution machinery. Its provider/model identity,
credentials, tool permissions and budgets must be explicit. Do not require two
vendors, assume a CLI accepts unverified flags, or treat provider subscriptions
as a right to resell access. Remote/customer runners may need outbound polling;
that does not justify a required central relay for every deployment.

Keep revision binding, evidence checks, safe paths, deduplication and failure
visibility. Evaluate separate verification and graph retrieval against simpler
baselines before making them universal requirements. Deterministic unit tests
are not evidence that a reviewer catches real defects without noise.

The first implemented slice captures local source bytes and validates reports,
not agent execution. Identity includes base/head commits, a canonical workspace
digest, and a digest of captured change data; HEAD alone cannot identify local
dirty edits. The validator checks identity, head-side diff anchors, verbatim
anchor evidence, and declared coverage. Reports distinguish completed, partial, failed and
cancelled runs. Rejected data fails the report instead of being silently
removed to manufacture an apparently clean result. Agent-quality comparisons
are future operator-run local work, not a committed synthetic benchmark or
part of the offline unit suite.
