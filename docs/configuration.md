# Implemented configuration

There is no v2 configuration file, settings database, provider login, server URL,
repository policy resolver or organization policy yet. Proposed CLI settings in
[the roadmap](cli.md) are not currently parsed. Files in a reviewed repository
such as `.diffuse/` or instruction documents are captured as ordinary source;
they do not currently configure review behavior.

## CLI

| Invocation | Behavior |
| --- | --- |
| `diffuse`, `help`, `-h`, `--help` | Print top-level help |
| `version`, `--version` | Print the development version; not a release identity |
| `capture [--base REV] [--include-untracked]` | Print a local change manifest |
| `capture --help` | Print diagnostic flag help |

Capture defaults to `--base HEAD` and excludes non-ignored untracked files unless
requested. It accepts no positional repository argument; run from the checkout
or a subdirectory. Bases must resolve locally to commits; unborn HEAD, absent
revisions and unsupported repositories fail rather than fetch or infer a base.
Flags are defined with the standard Go flag parser, not a persisted settings layer.
See [capture](capture.md) for input semantics, limits and source disclosure.

### Current process exit codes

| Code | Meaning |
| --- | --- |
| `0` | Help/version printed or capture manifest written successfully |
| `1` | Capture/read/resolve/output failure |
| `2` | Unsupported command or invalid arguments |

Interrupt/termination signals cancel capture; its handled failure returns `1`.
These are current diagnostic semantics, not the future `review status` contract.
No review was completed merely because capture returned zero.

## Environment and secrets

The CLI does not load `.env` or read provider keys. `PATH` locates the Git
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
Future credentials need an explicit local storage/authentication contract before
any agent adapter is enabled.

## Optional development PostgreSQL

Only Compose reads these `.env` entries:

| Variable | Default / requirement |
| --- | --- |
| `POSTGRES_PASSWORD` | Required, unique operator-supplied password; the example is blank |
| `DIFFUSE_POSTGRES_PORT` | `5433`, bound only on `127.0.0.1` |

The development project is `diffuse-v2-dev`, database/user are `diffuse_v2` and
`diffuse`, and the data volume is project-scoped. Native capture/tests neither
connect to it nor use its password. See [deployment](deployment.md).

Do not confuse this with runtime application configuration. A persistent store,
application DATABASE_URL, migrations, authentication and production settings do
not exist yet. Test data must be disposable and separate from operator databases.
