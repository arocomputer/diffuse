# Configuration

Diffuse stores personal settings in `~/.diffuse/config.json`. Set `DIFFUSE_HOME`
to an absolute directory to relocate everything. Edit the file directly or
use `diffuse settings`. Use the [personal JSON schema](config.schema.json)
for editor completion. A minimal configuration selects a provider and model
in a single string.

```json
{ "model": "chatgpt/gpt-6.1-terra" }
```

Use `{"provider":"openai"}` to follow a preset's default model instead.
Only the first slash separates the provider from the model. Diffuse rejects
unknown and duplicate keys. Files are written atomically with mode 0600
under a private directory. `diffuse setup` replaces the default reviewer
and keeps favorites, timeout, review assignments and context grants.

[Repository configuration](usage.md#context-files) has a separate, restricted
schema. Repositories can supply instructions and context or add exclusions.
Only personal settings can authorize destinations or enable experiments.

## Upgrading

Finish active reviews and stop automatic reviews with `diffuse down` before
upgrading. `diffuse doctor` reports pending moves. A normal command such as
`diffuse history` migrates the old storage layout. Previews leave files in place.
Valid `config.toml` settings are converted once, with the original retained.
Existing JSON takes precedence, including errors. Check for conflicts before
removing old files. Keep every copy private.

| Previous home entry | Current location |
| --- | --- |
| `config.toml` | `config.json` |
| `chatgpt.key` | ChatGPT session in `auth.json` |
| `rules.md` | `AGENTS.md` |
| `reviews/` | `sessions/` |
| `watch/` | `data/github/` |
| `videos/` | `data/recordings/` |
| `cache/` | `data/cache/` |

The GitHub directory contains private machine credentials and pending jobs.
Only the model catalog cache is disposable. Run `diffuse up` when you want to
resume automatic reviews.

## Providers

Run `diffuse login` to choose a hosted provider or name one directly.
Login works on a fresh install. It selects the provider for subsequent reviews
after sign-in succeeds. Signing in to the current provider keeps the selected
model. Switching providers uses the new provider's default and preserves the
review timeout. Use `diffuse setup` to select a model or configure an endpoint
without signing in.

The API-key and local presets come from the [models.dev](https://models.dev)
catalogue (MIT) and committed in `src/store/config/table.go`. The table selects
the transport, allowed endpoint and default for each provider. Diffuse reads the
committed snapshot offline. Only a maintainer running `./x providers` can
change the built-in defaults and destinations.

| Provider (`--provider`) | Key variable | Default model |
| --- | --- | --- |
| `chatgpt` | browser sign-in | first visible model on your ChatGPT plan |
| `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-5-5` |
| `openai` | `OPENAI_API_KEY` | `gpt-6.1-sol` |
| `openrouter` | `OPENROUTER_API_KEY` | `anthropic/claude-sonnet-5.5` |
| `opencode`, `opencode-go` | `OPENCODE_API_KEY` | `claude-sonnet-5-5`, `kimi-k3.1-pro` |
| `google`, `xai`, `deepseek`, `mistral` | `GOOGLE_API_KEY`, `XAI_API_KEY`, `DEEPSEEK_API_KEY`, `MISTRAL_API_KEY` | `gemini-4-argon`, `grok-4.7`, `deepseek-v4-pro`, `mistral-large-4` |
| `ollama`, `lmstudio` | none (a local server on `127.0.0.1`) | name the model you have loaded |
| `custom` | `apiKeyEnv` (default `DIFFUSE_API_KEY`) | name it, with `--endpoint` (your own Chat Completions URL) |

Defaults are mid-priced flagship models chosen by hand, not "the newest": the newest tool
calling model is often the cheapest tier, a free preview or an experiment. The generator
checks each default still exists and can call tools, and prints newer models for a person
to consider. Choose a model that supports streaming and tools. To override the default, pass `--model` to `setup`, or edit the
file. The table is a snapshot (`store.Snapshot`); refresh it with `./x providers` when
releasing.

## Reviewer settings

Run `diffuse settings` in a terminal. Each confirmed change is saved immediately.
Choose **Done** or press Esc at the top level to exit.

1. Choose **Connect a provider** to save a hosted key or sign in with ChatGPT. You can also set
   the environment variable from the table. Connecting an account leaves the
   active reviewer alone.
2. Choose **Refresh models** to fetch public metadata from models.dev.
   You can do this separately with `diffuse settings --refresh`. No provider
   key or repository content goes to models.dev. The last successful download
   stays in `~/.diffuse/data/cache/models.json`. A fresh installation works offline
   with the built-in choices. ChatGPT choices come from the last sign-in.
3. Open **Default model**. Type part of a provider or model ID, use ↑ and ↓
   to move and press Enter to switch. Esc clears the search first, then goes
   back. The picker shows hosted providers with a saved key or an environment
   variable. Use `diffuse setup` for a local server or custom URL.
4. Use **Favorites** to shorten that list. Space toggles a model and Enter
   saves your favorites. Clear every selection to show all connected models.
   Favorites only affect the picker.
5. Choose **Review timeout** to change the deadline. **Disconnect a provider**
   removes only its saved entry after confirmation. If an environment key is
   still set, unset it separately.

The catalog contributes model IDs, context sizes and reasoning support for
non-deprecated models with text input, text output and tools. A listed model
may still be unavailable to your account or incompatible with streaming.
The picker keeps manually configured and favorite IDs available offline.
Favorites appear first with a star. Completed reviews in your
Diffuse home put recently used models next. This only affects the picker.
Catalog entries cannot change the endpoint, protocol or credential source.

## Review models

Use **Review models** in `diffuse settings` to assign medium, deep and verification
models from your connected providers. Each assignment is optional. Set **Default
model** first. Clear an assignment to use the default for automatic levels or
the current reviewer for verification.

For example, if your ChatGPT plan lists these models, you can use the following
settings in `~/.diffuse/config.json`.

```json
{
  "model": "chatgpt/gpt-6.1-terra",
  "review": {
    "medium": "chatgpt/gpt-6.2-sol",
    "deep": "chatgpt/gpt-6.3-astra",
    "verification": "chatgpt/gpt-6.2-sol",
    "auto": false
  }
}
```

- `diffuse review --level medium` and `--level deep` require an assignment.
  `--level default` pins your usual model. Each pin disables automatic selection.
- `diffuse review --level auto --dry-run` previews the choice. Add `--verbose` for the reason.
  Enable **Auto** (`"auto": true`) to apply this on every unpinned run.
  Selection runs locally without a model request. Only disclosed changes count.
  Authentication, authorization, permission, credential and migration path
  components trigger deep review, as do 15 files or 1,000 changed lines.
  Otherwise, 5 files or 200 changed lines trigger medium. Smaller changes and
  unassigned automatic levels use the default. These thresholds are heuristics.
- `--verify` enables a separate session only when a completed review has findings.
  A configured verifier can receive the same disclosed source and the findings.
  Both sessions have their own time and request budgets.

A model ID starts with the provider and a slash. The remaining model name
can contain slashes. Each provider uses its own credentials. Only the default
provider inherits its configured key variable or custom URL. Editing favorites
keeps existing assignments intact. Diffuse checks fixed destinations
before capture. When selection depends on the change, the chosen reviewer is
checked after local capture. Preview the destination before
enabling automation, especially when levels use different providers.

`diffuse status` shows **Auto** for automatic levels or alternate reviewers.
Only automatic levels and alternatives on eligible providers appear there. Each run shows the single model
selected for that change. A separate verifier appears only when it runs.

### Cross-lab review

Use **Alternate reviewers** to allow a different lab to review work when
the selected reviewer and author appear to come from the same lab. Clear
the list to disable it. For example, on a multi-lab gateway, add a list
like this inside `review`, using IDs available on your account.

```json
{
  "alternates": ["opencode/claude-sonnet-5-5", "opencode/gpt-6.1-terra"],
  "labs": { "opencode/team-alias": "moonshot" }
}
```

Diffuse considers alternatives in file order after selecting the level.
The first known different lab wins, regardless of tier or price. The picker
keeps existing order and appends new selections in picker order. Use the
optional `labs` table to identify aliases or a new lab by exact model ID.
For example, GPT and Codex map to `openai`, Claude to `anthropic`, Gemini to
`google`, Kimi to `moonshot`, Qwen to `alibaba` and GLM to `zai`. The gateway
itself gives no evidence of authorship.

For committed changes, Diffuse checks up to 64 commits for `Co-authored-by`,
`Generated-by` and `AI-Lab` trailers. It also checks branch prefixes like
`codex/` and matching GitHub event title tags like `[Claude]`. These hints
stay local and can only select alternatives on the same provider. Unknown
or conflicting evidence leaves the selected reviewer in place. Working
tree reviews skip detection.

Use `diffuse review --working --author-lab openai --dry-run` to supply the lab
directly. An explicit lab can select a configured alternative on another
provider. Only supply trusted values in CI. No second review runs for lab
selection. Verification follows its own setting.

## ChatGPT subscription

Run `diffuse login chatgpt` in an interactive terminal. Open the private link in
your browser, select your account and approve plan use. On the same computer,
the browser normally returns to Diffuse automatically.

**Over SSH or in a container**, the browser may say it cannot connect after
approval. Copy the full address starting with `http://127.0.0.1:` from the
browser's address bar. At **Paste callback URL** in the original terminal,
paste that address and press Enter. A row of `#` characters and a byte count
confirm input without displaying the URL. No port forwarding is needed.
You can correct a mistaken paste while the same sign-in is pending.

Keep both URLs private. Only paste the redirect into the Diffuse sign-in you
started on a trusted machine. That machine will store the session. Diffuse
waits up to five minutes. Press Ctrl-C to cancel. If you lose the terminal,
start a new login immediately and use the new link. An older pending sign-in
cannot overwrite a newer saved session.

Diffuse uses [Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source)
and lists models available to that account. The first login selects the first
visible model. Use `diffuse setup --provider chatgpt --model <id>` to choose another
eligible model. Plan requests consume subscription usage. This provider ignores
API key variables and rejects `apiKeyEnv`. Use `diffuse login openai` for API billing.

Diffuse saves the session unencrypted in `~/.diffuse/auth.json` with
the private permissions described below. Keep it on this host. Reviews renew
expiring tokens under a lock. `diffuse doctor` checks the local session offline.
`diffuse logout chatgpt` requests revocation and clears local tokens even if
revocation cannot be confirmed. It retains the host ID, client ID and account
identifier for the next sign-in. Uninstalling with `--all` removes those too.

## Save a provider key

Store one API key per built-in hosted provider. Login selects that provider.
To save a credential and keep the current reviewer, use **Connect a provider**
in `diffuse settings`. With no argument, logout uses the configured provider.

```sh
diffuse login anthropic
diffuse login openai
diffuse login --list
diffuse doctor --online anthropic
diffuse logout openai
```

Enter each key at the hidden prompt. Login checks access before saving when the provider supports verification.
You have up to three attempts for malformed keys and HTTP 401 responses.
Cancellation, network errors and failed checks leave the old entry intact.
Use `diffuse login <provider> --offline` to deliberately save an
unverified key. OpenCode Zen always uses an unverified key prompt because
it has no protected account check.
The provider picker marks existing keys. Listing shows only saved provider
IDs. Logout removes one local entry and leaves the other logins intact.
Revoke compromised keys in the provider console too.

Each hosted entry uses the form `{"openai":{"api_key":"…"}}`. Diffuse keeps
its own file and never reads Ask’s credentials. Run `diffuse login --migrate`
once to normalize older `type` and `key` entries or import separate
`auth-<provider>.key` files. It checks each private file and verifies
the combined store before removing the originals. If two different keys
exist for one provider, migration stops and leaves both copies alone.

API keys are stored in **plain text** in `~/.diffuse/auth.json`, or in
`auth.json` under `DIFFUSE_HOME`. The file uses mode `0600` and the
directory uses `0700`. Programs running as you can read every entry.
Keep it out of shared or synced directories. For encrypted storage, use a
secret manager and an environment variable. A nonempty environment key
takes precedence over the saved account. Custom URLs, local providers and
nonstandard `apiKeyEnv` names use environment variables only.

If your home directory is a Git checkout, ignore the entire `/.diffuse/`
directory. Every enclosing repository must ignore the directory and
credential file (`auth.json`). Login checks before prompting and before saving. Tracked files
are refused even if an ignore rule matches them.

## Check an account

`diffuse doctor` shows the current reviewer’s key source offline.
`diffuse doctor --online <provider>` checks the effective credential, including
any environment override for that preset. Use `diffuse doctor <provider>` for
a local check only. Omit the provider name to check the current configuration.
ChatGPT, local servers and custom URLs use local checks only.

Login and online checks use fixed provider URLs. [OpenCode Go](https://opencode.ai/docs/go/)
checks three usage windows and OpenRouter checks key usage. For the other
supported services, the model list must reject an anonymous request before
Diffuse sends a key. A restricted key may lack permission to list models.
No check sends source or runs a model. Success cannot confirm access to
a specific model. A 401 means a rejected credential. For a 403, check the
key permissions and workspace. For a 429, try again later.

## OpenCode

Run `diffuse login opencode` and choose **Zen** (pay as you go) or **Go**
(subscription). The picker highlights the active plan. Use `diffuse login opencode-zen`
or `diffuse login opencode-go` to skip the picker. Zen prompts for an unverified
key. Go checks the key unless you pass `--offline`.

The two plans keep separate saved keys and endpoints. Zen keeps the `opencode`
ID in settings and `diffuse login --list`. Go keeps `opencode-go`. Both honor
`OPENCODE_API_KEY` when set. Unset it to use plan-specific saved keys.

```sh
diffuse login opencode-go
diffuse doctor --online opencode-go
diffuse setup --provider opencode-go --model deepseek-v4.1-flash
```

The CLI sends model requests directly and has no dependency on an
OpenCode installation. For `deepseek-v4.1-flash` on OpenCode Go, Diffuse requests
low reasoning effort and up to 8,192 completion tokens per turn. Reasoning and
tool calls share that limit. Other API-key models default to 4,096 tokens per turn.
The overall review deadline and byte budgets apply to every model.

## The config file

Choose a preset or specify a custom Chat Completions URL. Only `custom`
accepts an endpoint override. A local endpoint may omit a key.

```json
{
  "model": "openrouter/anthropic/claude-sonnet-5.5",
  "favorites": ["openrouter/anthropic/claude-sonnet-5.5", "openai/gpt-6.1-sol"],
  "apiKeyEnv": "OPENROUTER_API_KEY",
  "timeout": "5m"
}
```

```json
{
  "model": "custom/my-model",
  "endpoint": "http://127.0.0.1:8000/v1/chat/completions"
}
```

### Experimental code mode

Set `"experimental": {"codeMode": true}` in personal settings to let the
reviewer filter a page of search results locally. This is disabled by default.
The tool interprets up to eight literal filters on contiguous source windows.
`path` and `skip-path` select files, while `near` and `omit` filter by text.
For example, `skip-path _test.go` followed by `near Encode(` selects candidate
serialization paths. A filter can hide important counterexamples.

Each invocation uses one search under the normal tool budget and a two-second
deadline. The language offers no shell, general-purpose code execution,
network or host file operations. Only visible complete lines count as evidence.

## Provider protocols

The `diffuse` reviewer speaks three protocols, chosen by the provider. They share one
bounded loop, the same review tools and the same report validation. Endpoints
must be HTTPS or literal loopback HTTP. Diffuse rejects URL credentials,
queries, fragments and redirects. It uses no proxy or fallback provider.
Missing credentials stop the run before any model request.

On a temporary provider error or an interrupted stream, Diffuse can
[resume the current turn](how-it-works.md#provider-worker) up to twice
within the existing request and time limits. Each attempt sends the
retained conversation to the same endpoint and can incur provider charges.

Install [Bun](https://bun.sh) 1.4.5 in a trusted absolute directory on `PATH`
for every built-in provider, including existing configurations. The embedded
worker requires streaming server-sent events (SSE) and function tools. Custom
gateways must support these at the exact URL configured in `endpoint`. Diffuse
rejects incomplete streams and never retries with a different protocol.

- **OpenAI Responses** uses the `openai` preset and `OPENAI_API_KEY`. The worker
  sends `store: false` and `max_output_tokens`. The `chatgpt` preset uses the same
  Responses endpoint with a plan token, `store: false`, the `diffuse` tool namespace
  and a provider-managed output limit.
- **Chat Completions** requires strict function tools, `max_completion_tokens`
  and `store: false`. The worker requests usage with `stream_options.include_usage`.
  [OpenCode Go](https://opencode.ai/docs/go/) also requires a stable session ID.
  Diffuse generates a random UUID per review and sends it as `x-opencode-session`
  only to the OpenCode Go API. It contains no repository or account identifiers.
- **Anthropic Messages** sends `x-api-key` and `anthropic-version: 2023-06-01`.
  The worker replays signed thinking blocks and groups tool results by turn.

Refused tool calls return a message starting with `error:`.
The harness accepts findings through `report`, earlier issue assessments through
`recheck` and the outcome through `finish`. A text reply before `finish` gets one
reminder. Gemini's native API, Azure's `api-key` header, Bedrock and Vertex request
signing remain unsupported. The offline suite uses fake providers.

| Key | Default | Allowed |
| --- | --- | --- |
| `timeout` | `5m` | `1s`–`1h`, whole seconds; the one bound on a review. The `diffuse` reviewer also stops at 48 model requests or 256 tool calls |


## Environment and secrets

The CLI never loads `.env`. Diffuse itself reads these variables, and no others:
`DIFFUSE_HOME` (where its directory is); the key variable the config names; for
`--publish`, the GitHub variables in [github](github.md) and `DIFFUSE_BOT_LOGIN`, the
login the token posts as when it is not `github-actions[bot]`, `DIFFUSE_RELEASE_URL`,
the release API base `diffuse update` checks ([update](usage.md#update)); `NO_COLOR`,
`TERM` and `COLUMNS` for terminal output. `PATH` locates Git and Bun; `TMPDIR` affects where
captured source is briefly written for diffing (removed on normal exit; a crash can leave
files behind, so restrict access to your temporary storage). Git runs with an allowlisted
environment, an isolated temporary `HOME`, no global or system configuration and no
ambient `GIT_*` overrides. Do not put keys in arguments, images, test fixtures or
manifests.

Review history lives under `~/.diffuse/sessions` ([usage](usage.md#saved-reviews)).
