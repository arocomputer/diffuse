# Configuration

Execution is configured by named **profiles** in `~/.diffuse/config.toml`
(`DIFFUSE_HOME` relocates the directory; it must be absolute). `diffuse setup` writes a
profile and `diffuse settings` edits the file; you can also edit the TOML directly. The
directory is created `0700` and the file `0600`, written atomically. Unknown keys are
errors, so a typo cannot silently change how a review runs. Saving rewrites the file and
drops comments.

Files in a reviewed repository, including `.diffuse/` and instruction documents, never
configure execution, and known agent-configuration paths are withheld from the model.

A review uses the profile named by `--profile`, else `DIFFUSE_PROFILE`, else
`default_profile`. There are no per-run overrides, so a review is reproducible from its
profile. Names are 1-32 lowercase letters, digits, `-` or `_`.

## Providers and kinds

You normally don't write a profile: `diffuse setup` does. Providers are **data, not code**:
a name, a request URL, the variable holding its key, and a default model, generated from
the [models.dev](https://models.dev) catalogue (MIT) and committed in `src/providers`. They
all speak one of two protocols (OpenAI-style Chat Completions, which nearly every provider
offers, or Anthropic's Messages), so adding one is a table row, not new code.

| Provider (`--reviewer`) | Key variable | Default model |
| --- | --- | --- |
| `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-5-5` |
| `openai` | `OPENAI_API_KEY` | `gpt-6.1-sol` |
| `openrouter` | `OPENROUTER_API_KEY` | `anthropic/claude-sonnet-5.5` |
| `opencode`, `opencode-go` | `OPENCODE_API_KEY` | `claude-sonnet-5-5`, `kimi-k3.1-pro` |
| `google`, `xai`, `deepseek`, `mistral` | `GOOGLE_API_KEY`, `XAI_API_KEY`, `DEEPSEEK_API_KEY`, `MISTRAL_API_KEY` | `gemini-4-argon`, `grok-4.7`, `deepseek-v4-pro`, `mistral-large-4` |
| `ollama`, `lmstudio` | none (a local server on `127.0.0.1`) | name the model you have loaded |
| `api` | `api_key_env` in the profile | name it, with `--endpoint` |

Defaults are mid-priced flagship models chosen by hand, not "the newest": the newest tool
calling model is often the cheapest tier, a free preview or an experiment. The generator
checks each default still exists and can call tools, and prints newer models for a person
to consider. Any model the provider offers works: pass `--model`, or edit the profile. The
table is a snapshot (`providers.Snapshot`); refresh it with `./x providers` when releasing.

A profile stores the result in one of these kinds:

| Kind | Runs | Needs |
| --- | --- | --- |
| `api` | An OpenAI-style Chat Completions endpoint (every provider above except Anthropic, plus vLLM, Azure chat and anything compatible) | `endpoint`, `model`; key in `api_key_env`, required unless the endpoint is on `127.0.0.1` |
| `anthropic` | Anthropic's Messages API | `model`; key in `ANTHROPIC_API_KEY` |
| `claude` | Diffuse's own copy of Claude Code, in a sandbox ([agents](agents.md)) | signed in by `diffuse setup` |
| `codex` | Diffuse's own copy of Codex, in a sandbox | signed in by `diffuse setup` |
| `command` | Any program: prompt on stdin, JSON report on stdout | `command` |

```toml
default_profile = "claude"

[profile.claude]
kind = "claude"                   # or "codex"
model = "sonnet"                  # optional; the agent's default otherwise
pass_env = ["ANTHROPIC_API_KEY"]  # optional: variables forwarded to the agent
sandbox = "bwrap"                 # bwrap (default when installed) or none

[profile.sonnet]
kind = "anthropic"
model = "your-model-id"

[profile.local]
kind = "api"
endpoint = "http://127.0.0.1:8000/v1/chat/completions"
model = "my-model"
api_key_env = "DIFFUSE_API_KEY"   # the variable's name, never the key
timeout = "5m"                    # optional budgets, see below
max_requests = 12

[profile.mine]
kind = "command"
command = ["my-agent", "--review"]
```

`executable` points a `claude` or `codex` profile at a binary you manage yourself instead of
Diffuse's pinned copy (advanced; then the flags may not match what Diffuse was tested with). `command` is a JSON array; `pass_env` is a
list. Provider keys are only ever **named** in a profile; they live in the environment or
your secret manager and go into the request header alone, never into the prompt, a
subprocess environment, the result or saved history.

## API protocols

The two API protocols share one bounded loop, the same two captured-source tools and the
same report validation. Endpoints must be HTTPS (or literal loopback HTTP); URL
credentials, queries and fragments are rejected; there are no redirects, proxies,
retries or fallbacks. A missing key for a hosted endpoint fails before any source is
captured.

- **Chat Completions** needs function tools, JSON-object output, `max_completion_tokens`
  and `store:false` together; a model-specific restriction is an error, not a reason to
  silently change parameters.
- **Anthropic Messages** sends `x-api-key` and `anthropic-version: 2023-06-01` with
  client tools; assistant content is replayed verbatim.

The final message may be wrapped in a Markdown fence or short prose; the JSON inside is
still decoded strictly and validated. Not supported: streaming, Gemini's native API,
Azure OpenAI's `api-key` header, OpenAI's Responses API (Chat Completions covers OpenAI),
Bedrock and Vertex request signing. The provider endpoints were taken from the
catalogue and the providers' documentation and tested against fakes; no live request has
been made to any of them.

| Profile field | Default | Allowed |
| --- | --- | --- |
| `timeout` | `5m` (agents `10m`) | `1s`–`1h`, whole seconds |
| `max_requests` | `12` | `1`–`64` |
| `max_tool_calls` | `64` | `1`–`512` |
| `max_completion_tokens` | `4096` | `1`–`16384`, per request |

## Environment and secrets

The CLI never loads `.env`. `DIFFUSE_HOME` and `DIFFUSE_PROFILE` are the only variables
Diffuse itself reads, apart from the key variables a profile names and, for `--publish`,
the GitHub variables in [github](github.md). `PATH` locates Git; `TMPDIR` affects where
captured source is briefly written for diffing (removed on normal exit; a crash can leave
files behind, so restrict access to your temporary storage). Git runs with an allowlisted
environment, an isolated temporary `HOME`, no global or system configuration and no
ambient `GIT_*` overrides. Do not put keys in arguments, images, test fixtures or
manifests.

Review history lives under `~/.diffuse/reviews` ([usage](usage.md#saved-reviews)); the
managed agents and their sign-ins live under `~/.diffuse/agents/<name>`, separate from any
agent you installed yourself.
