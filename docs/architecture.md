# V2 foundation decisions

## Product

Build the independently operable reviewer first. Solo developers and
enterprises get the same capabilities. No hosted account, plan, license check,
or Aro endpoint is required. Future hosting must not become a hidden dependency
of the self-hosted path. Licensing is not decided yet.

## Language and layout

Go is the chosen backend language because the application orchestrates Git,
HTTP, persistence, indexing and external agent processes. Its operational
footprint and concurrency model fit a self-hosted service. It does not make
review quality automatic, and Python or TypeScript are not inherently incapable
of running workers. There is no evidence for the earlier numerical rewrite
schedule or productivity claims; do not plan around those estimates.

Use one module with source under `src/`: `cmd/diffuse`, `core`, `engine`,
`server`, and `runner`. Do not create a `cloud` package, separate SDK, public
wire protocol, or fleet of microservices before a concrete use needs them.
Separate execution processes when credentials require it; directory names
alone do not establish isolation.

## Deployment

Native development and containers are both supported build paths for the CLI
scaffold. A static, dependency-free reviewer is **not** promised: Git is an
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

An agent is replaceable execution machinery. Its provider/model identity,
credentials, tool permissions and budgets must be explicit. Do not require two
vendors, assume a CLI accepts unverified flags, or treat provider subscriptions
as a right to resell access. Remote/customer runners may need outbound polling;
that does not justify a required central relay for every deployment.

Keep revision binding, evidence checks, safe paths, deduplication and failure
visibility. Evaluate separate verification and graph retrieval against simpler
baselines before making them universal requirements. Deterministic unit tests
are not evidence that a reviewer catches real defects without noise.
