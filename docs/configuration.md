# Implemented configuration

Execution is configured by named profiles in `~/.diffuse/config.toml`
(`DIFFUSE_HOME` relocates the directory; it must be absolute). There is no
settings database, subscription login, server URL, repository policy resolver or
organization policy yet. Files in a reviewed repository
such as `.diffuse/` or instruction documents do not configure execution. Known
agent instruction/configuration paths are withheld by preparation unless the
operator explicitly allows them. They never gain privileged instruction status.

## Profiles

`diffuse init` writes a profile; `diffuse settings list|get|set|unset|path` edits
the file. The directory is created `0700` and the file `0600`, written atomically.
Unknown keys are errors, so a typo cannot silently change how a review runs.
Saving rewrites the file and drops comments.

```toml
default_profile = "local"

[profile.local]
kind = "api"                 # api, anthropic, openai, claude, codex or command
endpoint = "http://127.0.0.1:8000/v1/chat/completions"
model = "my-model"
api_key_env = "DIFFUSE_API_KEY"   # the variable's name, never the key
timeout = "5m"               # optional budgets; see review.md
max_requests = 12
```

Hosted-provider profiles need only a model; the provider's endpoint and key variable
are built in (see [review](review.md#supported-api-protocols)):

```toml
[profile.sonnet]
kind = "anthropic"           # or "openai"
model = "your-model-id"      # key from ANTHROPIC_API_KEY (OPENAI_API_KEY for openai)
```

Agent profiles run an external agent instead of calling an endpoint
([agents](agents.md)):

```toml
[profile.claude]
kind = "claude"              # or "codex"
model = "sonnet"             # optional; the agent's own default otherwise
pass_env = ["ANTHROPIC_API_KEY"]   # optional: variables forwarded to the agent
sandbox = "bwrap"            # bwrap (default when installed) or none
verify = true                # optional: agreement check on every review

[profile.mine]
kind = "command"
command = ["my-agent", "--review"]   # prompt on stdin, JSON report on stdout
```

`executable` overrides the vendor binary name. `command` is a JSON array; `pass_env`
is a list (comma-separated on the command line).

Precedence, highest first: command-line flag, `DIFFUSE_*` environment variable,
selected profile, built-in default. The profile is chosen by `--profile`, then
`DIFFUSE_PROFILE`, then `default_profile`. `DIFFUSE_ENDPOINT` and `DIFFUSE_MODEL`
override the profile's values. With no profile, `review` fails and points at
`diffuse init`; passing a complete `--endpoint` and `--model` works without a file.
Profile names are 1-32 lowercase letters, digits, `-` or `_`. `--endpoint` and
`DIFFUSE_ENDPOINT` apply only to api profiles.

## CLI

Commands, flags and exit codes are in the [CLI reference](cli.md). Flags use the
standard Go parser, not a persisted settings layer. `debug capture` defaults to
`--base HEAD` and excludes non-ignored untracked files unless requested. It
accepts no positional repository argument; run from the checkout or a
subdirectory. Bases must resolve locally to commits; unborn HEAD, absent
revisions and unsupported repositories fail rather than fetch or infer a base.
`--committed` switches to committed-object source and a unique merge-base; when
no base is supplied, a single local remote HEAD must identify the default.
It rejects untracked inclusion as an invalid combination. Discovery ambiguity,
unrelated histories and multiple merge bases are errors, not guessed fallbacks.
See [capture](capture.md) for input semantics, limits and source disclosure.

## Environment and secrets

The CLI never loads `.env`. Only `review` reads the profile's provider-key environment
variable (`DIFFUSE_API_KEY` by default, selected with `api_key_env` or `--api-key-env`). Missing keys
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

Review history is written under `~/.diffuse/reviews` (mode `0600`, directory
`0700`); see [review](review.md#saved-reviews).

## Optional development PostgreSQL

Only Compose reads these `.env` entries:

| Variable | Default / requirement |
| --- | --- |
| `POSTGRES_PASSWORD` | Required, unique operator-supplied password; the example is blank |
| `DIFFUSE_POSTGRES_PORT` | `5433`, bound only on `127.0.0.1` |

The development project is `diffuse-v2-dev`, database/user are `diffuse_v2` and
`diffuse`, and the data volume is project-scoped. Native capture/tests neither
connect to it nor use its password. See [deployment](deployment.md).

Compose is not automatic application configuration. The CLI never connects to
it; it exists for the future server's job store and its integration tests.
No production settings, service login or multi-user authorization exists yet.
Test data must be disposable and separate from operator databases.
