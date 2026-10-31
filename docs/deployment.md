# Development deployment

There is no deployable review service yet. These commands build the CLI
and optionally provision a local development database. Do not expose either as
a production reviewer or migrate a v1 database with v2 tooling.

## Native CLI

Install Go 1.27.3, Git, and a C compiler. Run `./x check`, `./x build`, and
`./bin/diffuse help`. No provider key, database or `.env` is required.
The `capture` command reads the current local repository, without an agent or
network call. See [capture](capture.md) before sharing its JSON output.
The separate `review` command needs an explicitly configured model endpoint;
it may disclose admitted source. See [review](review.md). No external agent CLI
or process sandbox is required for its captured-only read/search tools.

## Container

`./x container` needs Docker Engine. It builds the image (running Go tests in
the builder) and checks the CLI under non-root, read-only, no-network runtime
constraints. It checks Git/CA roots, captures an edit in a synthetic tmpfs
repository, validates an anchor and confirms the index was not staged.
CI does this on native Linux amd64 and arm64 machines.
CI also starts PostgreSQL with an isolated job-specific project/volume and
checks a SQL connection before removing that disposable data. This tests the
database image setup, not any application schema or store.

For a manual invocation:

```sh
docker build --tag diffuse:v2-dev .
docker run --rm --read-only --network none --cap-drop ALL \
  --security-opt no-new-privileges:true diffuse:v2-dev help
```

No listening ports or pretend `/ready` endpoint are supplied. Docker is a
packaging option, not the future agent sandbox. Agent credentials must not be
put in this build context or image.

The full `./x container` check uses `scripts/smoke.sh` in container mode on stdin, not a
host checkout mounted into the image. Only its disposable tmpfs is writable.
There is no production service, health endpoint or agent container to start.
Use `./x smoke` for the same CLI behavior test natively when Docker is unavailable;
it does not prove the container restrictions work.
The builder's test/compile step has networking disabled. Base image digests
are pinned; later apt downloads are not bit-for-bit reproducible package pins.

## Optional PostgreSQL

```sh
cp .env.example .env
chmod 600 .env
# Edit .env and set a unique POSTGRES_PASSWORD.
docker compose config --quiet
docker compose up --detach --wait db
docker compose exec db pg_isready -U diffuse -d diffuse_v2
docker compose down
```

The project `diffuse-v2-dev` owns its own `pgdata` volume. The default host
binding is `127.0.0.1:5433`, not v1's `5432`. Do not override the project name
or attach v1 volumes. Optional review persistence can use this development database
only through an explicit URL and `database migrate`; Compose does not run migrations.
`pg_isready` checks availability, not application permissions or
migration correctness. The volume persists after `down`; deleting it is a
separate, explicit destructive action. Changing the env password does not
change an already-initialized database role password.

Tests must never inherit this `.env`. `./x integration` creates a separate owned
cluster; the development database is not a test target. See [storage](storage.md).
Backups, recovery, upgrades and production deployment remain unimplemented.
