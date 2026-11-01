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

## Profile kinds

| Kind | Runs | Needs |
| --- | --- | --- |
| `api` | An OpenAI-compatible Chat Completions endpoint (Ollama, vLLM, OpenRouter, Azure chat, Gemini's compatibility endpoint) | `endpoint`, `model`; key in `api_key_env` (default `DIFFUSE_API_KEY`) if the server wants one |
| `anthropic` | Anthropic's Messages API | `model`; key in `ANTHROPIC_API_KEY` |
| `openai` | OpenAI's Responses API, stateless | `model`; key in `OPENAI_API_KEY` |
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
kind = "anthropic"                # or "openai"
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

The three API kinds share one bounded loop, the same two captured-source tools and the
same report validation. Endpoints must be HTTPS (or literal loopback HTTP); URL
credentials, queries and fragments are rejected; there are no redirects, proxies,
retries or fallbacks. A missing key for `anthropic` or `openai` fails before any source
is captured.

- **Chat Completions** needs function tools, JSON-object output, `max_completion_tokens`
  and `store:false` together; a model-specific restriction is an error, not a reason to
  silently change parameters.
- **Anthropic Messages** sends `x-api-key` and `anthropic-version: 2023-06-01` with
  client tools; assistant content is replayed verbatim.
- **OpenAI Responses** runs with `store:false` and replays reasoning items with their
  encrypted content between tool turns.

The final message may be wrapped in a Markdown fence or short prose; the JSON inside is
still decoded strictly and validated. Not supported: streaming, Gemini's native API,
Azure OpenAI's `api-key` header, Bedrock and Vertex request signing. The Anthropic and
OpenAI protocols were implemented from the providers' documentation and tested against
fakes; no live request has been made.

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
