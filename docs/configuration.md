# Implemented configuration

There is no v2 configuration file, settings database, subscription login, server URL,
repository policy resolver or organization policy yet. Proposed CLI settings in
[the roadmap](cli.md) are not currently parsed. Files in a reviewed repository
such as `.diffuse/` or instruction documents do not configure execution. Known
agent instruction/configuration paths are withheld by preparation unless the
operator explicitly allows them. They never gain privileged instruction status.

## CLI

| Invocation | Behavior |
| --- | --- |
| `diffuse`, `help`, `-h`, `--help` | Print top-level help |
| `version`, `--version` | Print the development version; not a release identity |
| `capture [--base REV] [--committed \| --include-untracked]` | Print a local change manifest |
| `capture --help` | Print diagnostic flag help |
| `review --endpoint URL --model ID [--base REV]` | API-backed committed-branch review |
| `review --help` | Print review disclosure, credentials, output and budget flags |
| `review --database-env NAME --scope SCOPE --job-key KEY ...` | Opt in to durable execution/history |
| `review show\|status\|cancel ID [--database-env NAME]` | Read/cancel a persisted review, without a model |
| `database migrate [--database-env NAME]` | Explicit checksummed schema migration |

Capture defaults to `--base HEAD` and excludes non-ignored untracked files unless
requested. It accepts no positional repository argument; run from the checkout
or a subdirectory. Bases must resolve locally to commits; unborn HEAD, absent
revisions and unsupported repositories fail rather than fetch or infer a base.
Flags are defined with the standard Go flag parser, not a persisted settings layer.
`--committed` switches to committed-object source and a unique merge-base; when
no base is supplied, a single local remote HEAD must identify the default.
It rejects untracked inclusion as an invalid combination. Discovery ambiguity,
unrelated histories and multiple merge bases are errors, not guessed fallbacks.
See [capture](capture.md) for input semantics, limits and source disclosure.

### Current process exit codes

| Code | Meaning |
| --- | --- |
| `0` | Help/version printed or capture manifest written successfully |
| `1` | Capture/read/resolve/output failure |
| `2` | Unsupported command or invalid arguments |

Interrupt/termination signals cancel capture; its handled failure returns `1`.
These are current diagnostic semantics, not the future `review status` contract.
No review was completed merely because capture returned zero. Review has a
separate exit contract: `0` completed/no findings, `1` completed/findings,
`2` invalid configuration/arguments, `3` failed, `4` partial, `130` cancelled.
See [review](review.md) for all flags and failure behavior.

## Environment and secrets

The CLI never loads `.env`. Only `review` reads the named provider-key environment
variable (`DIFFUSE_API_KEY` by default, selected with `--api-key-env`). Missing keys
are allowed for local/unauthenticated endpoints; there is no ambient login or
provider fallback. Keys go only into the endpoint's Authorization header, never
the model prompt, subprocess environment or result. `PATH` locates the Git
executable. `TMPDIR` can affect the private temporary capture directory through
the OS runtime. Restrict access to your temporary storage: captured source bytes
are temporarily written there for diffing and are removed on normal unwinding;
forced termination or host failure can leave files behind.

Git children receive an allowlisted environment, isolated temporary HOME,
disabled global/system configuration and explicit safety overrides. Ambient
Git directory/index overrides and provider/SCM/database credentials are not
inherited. Repository configuration is not globally ignored: specific executable
extensions are disabled, and captured-byte diffing is isolated from repository
discovery. Do not claim this is a general sandbox.

Do not put keys in arguments, build args, images, test fixtures or manifests.
Subscription authentication and persistent credential storage remain unimplemented.

Durable review reads the explicitly named database URL variable only when
`--database-env` is set. Database/history commands default to `DIFFUSE_DATABASE_URL`.
Neither path reads `.env` or ambient PG credentials. `PGSERVICE` is rejected;
TLS/options and migration requirements are documented in [storage](storage.md).

## Optional development PostgreSQL

Only Compose reads these `.env` entries:

| Variable | Default / requirement |
| --- | --- |
| `POSTGRES_PASSWORD` | Required, unique operator-supplied password; the example is blank |
| `DIFFUSE_POSTGRES_PORT` | `5433`, bound only on `127.0.0.1` |

The development project is `diffuse-v2-dev`, database/user are `diffuse_v2` and
`diffuse`, and the data volume is project-scoped. Native capture/tests neither
connect to it nor use its password. See [deployment](deployment.md).

Compose is not automatic application configuration. The optional store connects
only through an explicit database URL and applies migrations only on request.
No production settings, service login or multi-user authorization exists yet.
Test data must be disposable and separate from operator databases.
