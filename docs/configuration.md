# Configuration

Diffuse has one reviewer, chosen by `diffuse setup` and stored in `~/.diffuse/config.toml`
(`DIFFUSE_HOME` relocates the directory; it must be absolute). The file is a handful of
flat keys; you can edit it by hand, and `diffuse setup` replaces it. The directory is
created `0700` and the file `0600`, written atomically. Unknown keys are errors, so a typo
cannot silently change how a review runs, and a config in the old multi-profile format
says so and asks you to run `diffuse setup`.

Files in a reviewed repository never configure execution, and known agent-configuration
paths are withheld from the model. The one repository file Diffuse reads on purpose,
`.diffuse/rules.md`, is guidance for the reviewer, taken from the base revision
([usage](usage.md#repository-guidance)); it cannot change how a review runs. The one
per-run switch is `review --verify`, which turns the [verification
pass](usage.md#verification-pass) on for that run; everything else is reproducible from
the config alone.

## Providers

The `diffuse` reviewer calls a model provider with your key; `diffuse setup` fills the
config in. Providers are **data, not code**: a name, a request URL, the variable holding
its key, and a default model, generated from the [models.dev](https://models.dev)
catalogue (MIT) and committed in `src/store/config/table.go`. The table selects
the transport, allowed endpoint and default for each provider. Diffuse reads the
committed snapshot offline. Catalog changes reach reviewers only after a maintainer
runs `./x providers` and reviews the diff.

| Provider (`--provider`) | Key variable | Default model |
| --- | --- | --- |
| `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-5-5` |
| `openai` | `OPENAI_API_KEY` | `gpt-6.1-sol` |
| `openrouter` | `OPENROUTER_API_KEY` | `anthropic/claude-sonnet-5.5` |
| `opencode`, `opencode-go` | `OPENCODE_API_KEY` | `claude-sonnet-5-5`, `kimi-k3.1-pro` |
| `google`, `xai`, `deepseek`, `mistral` | `GOOGLE_API_KEY`, `XAI_API_KEY`, `DEEPSEEK_API_KEY`, `MISTRAL_API_KEY` | `gemini-4-argon`, `grok-4.7`, `deepseek-v4-pro`, `mistral-large-4` |
| `ollama`, `lmstudio` | none (a local server on `127.0.0.1`) | name the model you have loaded |
| `custom` | `api_key_env` (default `DIFFUSE_API_KEY`) | name it, with `--endpoint` (your own Chat Completions URL) |

Defaults are mid-priced flagship models chosen by hand, not "the newest": the newest tool
calling model is often the cheapest tier, a free preview or an experiment. The generator
checks each default still exists and can call tools, and prints newer models for a person
to consider. Any model the provider offers works: pass `--model` to `setup`, or edit the
file. The table is a snapshot (`store.Snapshot`); refresh it with `./x providers` when
releasing.

## The config file

| `kind` | Runs | Needs |
| --- | --- | --- |
| `diffuse` | The built-in reviewer: a bounded model loop with the review tools (read, search, report and finish; a sandboxed bash in place of read and search where bubblewrap works, [how it works](how-it-works.md#the-sandboxed-bash-tool)), over the provider you name | `provider` (a preset above, or `custom` with `endpoint`); `model` when the provider has no default; the key in the provider's variable, required unless the server is on `127.0.0.1` |
| `claude` | Diffuse's own copy of Claude Code, in a sandbox ([agents](agents.md)) | signed in by `diffuse setup` |
| `codex` | Diffuse's own copy of Codex, in a sandbox | signed in by `diffuse setup` |

A config with the former `api` or `anthropic` kind is refused with a message to run
`diffuse setup`.

```toml
# The built-in reviewer with a preset provider
kind = "diffuse"
provider = "openrouter"               # an id from the table above, or "custom"
model = "anthropic/claude-sonnet-5.5" # optional when the provider has a default model
api_key_env = "OPENROUTER_API_KEY"    # optional; the variable's name, never the key
timeout = "5m"                        # optional, see below
verify = true                         # optional: re-check every review's findings with a second pass
```

```toml
# The built-in reviewer with your own Chat Completions URL
kind = "diffuse"
provider = "custom"
endpoint = "http://127.0.0.1:8000/v1/chat/completions"
model = "my-model"
```

```toml
# An agent
kind = "claude"                   # or "codex"
model = ""                        # optional; the agent's default otherwise
sandbox = "bwrap"                 # bwrap (default when installed) or none
pass_env = ["NODE_EXTRA_CA_CERTS"] # optional: extra variables forwarded to the agent
```

`provider`, `endpoint` and `api_key_env` belong to `kind = "diffuse"`; `endpoint` only
with `provider = "custom"`. `executable`, `sandbox` and `pass_env` belong to `claude` and
`codex`. A key in the wrong place is an error, not ignored.

`executable` points a `claude` or `codex` reviewer at a binary you manage yourself
instead of Diffuse's pinned copy (advanced; the flags may then not match what Diffuse was
tested with). `pass_env` lists extra environment variables such as `NODE_EXTRA_CA_CERTS`;
`HTTPS_PROXY` is already forwarded automatically. It cannot override the agent's fixed
`PATH`, and forwarding a certificate path does not make that file visible: it must be
inside the sandbox's allowed mounts
([agent environment and mounts](agents.md#what-the-agent-can-see)). Provider keys are
only ever **named** in the config; they live in the environment or your secret manager
and go into the request header alone,
never into the prompt, a subprocess environment, the result or saved history.

## Provider protocols

The `diffuse` reviewer speaks three protocols, chosen by the provider. They share one
bounded loop, the same review tools and the same report validation. Endpoints must be HTTPS (or literal loopback HTTP); URL
credentials, queries and fragments are rejected; there are no redirects, proxies,
retries or fallbacks. A missing key for a hosted endpoint fails before any source is
captured.

- **OpenAI Responses** uses the `openai` preset and `OPENAI_API_KEY`. Install
  [Bun](https://bun.sh) 1.4.5 in a trusted absolute directory on `PATH`. This
  also applies to existing OpenAI presets after upgrading. The embedded worker
  streams one turn at a time with `store: false` and `max_output_tokens`. It
  keeps the conversation in memory. Only `read`, `search`, `report` and `finish`
  are offered. A ChatGPT or Codex login cannot supply this key.
- **Chat Completions** needs strict function tools, `max_completion_tokens` and
  `store:false` together; a model-specific restriction is an error, not a reason to
  silently change parameters. A refused tool call comes back as a tool message starting
  with `error:`.
- **Anthropic Messages** sends `x-api-key` and `anthropic-version: 2023-06-01` with
  client tools; assistant content is replayed verbatim, and a refused tool call is a
  `tool_result` marked `is_error`.

The model never writes a report document: findings and the outcome arrive through the
`report` and `finish` tools, and a text reply before `finish` gets one reminder. Gemini's native API,
Azure's `api-key` header, Bedrock and Vertex request signing remain unsupported. The provider endpoints were taken from the
catalogue and the providers' documentation and tested against fakes; no live request has
been made to any of them.

| Key | Default | Allowed |
| --- | --- | --- |
| `timeout` | `5m` (agents `10m`) | `1s`–`1h`, whole seconds; the one bound on a review. The `diffuse` reviewer also stops at 48 model requests or 256 tool calls, which a thorough investigation does not reach |
| `verify` | `false` | `true` runs the [verification pass](usage.md#verification-pass) on every review, about one more run each; any reviewer |

## Environment and secrets

The CLI never loads `.env`. Diffuse itself reads these variables, and no others:
`DIFFUSE_HOME` (where its directory is); the key variable the config names; for
`--publish`, the GitHub variables in [github](github.md) and `DIFFUSE_BOT_LOGIN`, the
login the token posts as when it is not `github-actions[bot]`, `DIFFUSE_RELEASE_URL`,
the release API base `diffuse update` checks ([update](usage.md#update)); `NO_COLOR`,
`TERM` and `COLUMNS` for terminal output; and, during `setup`, `SSH_CONNECTION`,
`SSH_TTY`, `DISPLAY` and `WAYLAND_DISPLAY` to tell whether a browser can open for an
agent's sign-in. `PATH` locates Git and Bun; `TMPDIR` affects where
captured source is briefly written for diffing (removed on normal exit; a crash can leave
files behind, so restrict access to your temporary storage). Git runs with an allowlisted
environment, an isolated temporary `HOME`, no global or system configuration and no
ambient `GIT_*` overrides. Do not put keys in arguments, images, test fixtures or
manifests.

Review history lives under `~/.diffuse/reviews` ([usage](usage.md#saved-reviews)); the
managed agents and their sign-ins live under `~/.diffuse/agents/<name>`, separate from any
agent you installed yourself.
