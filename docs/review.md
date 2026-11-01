# Local model review

`diffuse review` uses the shared engine, not an independent CLI implementation.
It captures source, applies disclosure rules, runs a bounded model investigation
over in-memory admitted source and validates the report. Results are saved as
[local history](#saved-reviews) with `show`, `status` and `list`. There is no
database, hosted account, safe resume or GitHub publication. Agent CLIs
are supported through [agent profiles](agents.md).
The implementation is tested offline; no useful-quality or live compatibility
claim follows from fake protocol responses.

## Choose an endpoint explicitly

```sh
./bin/diffuse init --endpoint http://127.0.0.1:8000/v1/chat/completions --model YOUR_MODEL
./bin/diffuse review
```

`init` stores the endpoint and model in a profile ([configuration](configuration.md#profiles));
`--endpoint`, `--model` and `--profile` override it for one run.

The URL is the **full Chat Completions URL**, not a base URL. HTTPS is required
except for literal loopback HTTP (`127.0.0.1` or `[::1]`, not a DNS name).
URL credentials, query strings and fragments are rejected. No default provider,
model inference, automatic proxy, redirect, retry or fallback exists. A failed
request is not silently resent, avoiding unknown duplicate provider charges.

Set `DIFFUSE_API_KEY` through your shell environment or secret manager when
needed, or select a different variable with the profile's `api_key_env` or `--api-key-env NAME`. Do not put keys
in arguments, URLs, `.env` files used by tests, images or tracked configuration.
The CLI does not read provider credential files. API authentication is separate
from agent sign-in, which the vendor performs ([agents](agents.md)).

An invocation explicitly authorizes sending admitted source to your endpoint.
Exclusions and destination are shown on stderr before model requests; they are
also recorded in JSON results. Rules are conservative heuristics, not a complete
secret detector. Review [preparation](preparation.md) and use exact, repeatable
`--exclude-path PATH` or `--allow-path PATH` overrides carefully. Allowing a
sensitive path can disclose credentials. Endpoint retention is the operator's
responsibility; `store:false` is requested, not proof of zero retention.

## Input and output

Committed branch source is the default, using a unique merge-base and local
default-branch discovery when `--base` is absent. Dirty context is ignored.
`--working` explicitly selects working-tree input, with exact-base semantics
(default HEAD). `--include-untracked` additionally includes non-ignored untracked
files only in working mode. There is no fetch or repository script execution.

`--format text` is the default. Findings include path, line, explanation and
captured added-line evidence, not a live-file reread. Control, bidirectional and
other invisible characters are escaped for terminal safety; printable Unicode is kept. `--format json` emits the validated report,
execution profile digest, statistics and exclusions. Model chatter, raw provider
errors, credentials and source transcripts are not printed or retained.

Exit codes are listed once, in the [CLI reference](cli.md#exit-codes).

## Instructions

`--instructions "focus on error handling"` adds operator guidance to the request the
model or agent receives. It is trusted (it comes from you, not the repository) but it
cannot override the output format, the exclusions or the rules in the prompt. It is
echoed on stderr, limited to 4000 bytes, and part of the saved-review key, so changing
it runs a new review instead of reusing a saved one.

## Saved reviews

Every review is saved under `~/.diffuse/reviews/<repository>/<id>.json` (private,
written atomically). The ID is derived from the pinned input and the execution
profile, so reviewing the same input with the same profile again prints the saved
result without a model request; `--rerun` forces a new run. Only a completed
review is reused. A run writes a `running` marker first; if its process dies the
record reports `interrupted`. If history cannot be written, the review still runs
and says so.

| Command | Behavior |
| --- | --- |
| `review show [ID]` | Reopen a review; with no ID, the newest for `HEAD`. IDs may be a unique prefix of four or more characters. |
| `review status [ID \| --commit SHA]` | One-line state with a script-friendly exit code ([CLI reference](cli.md#exit-codes)). |
| `review list [--limit N]` | Newest reviews for this repository. |
| `review prune [--keep N]` | Delete all but the newest N (default 50). |

Records contain the validated report and quoted changed lines, so they are
confidential source: protect `~/.diffuse` and its backups. They hold no
provider credentials, model transcripts or full source trees. `--format json`
output includes `review_id`.

Failed/cancelled reports contain no publishable findings. Partial output requires
a reason and cannot claim excluded-file coverage. Invalid model output fails as
a whole; findings are not silently dropped to manufacture clean completion.
Exact duplicate findings are rejected; semantic deduplication remains future work.
Source-containing output is still confidential. Capture failures can precede
the availability of an identity/report and are reported on stderr.

## Supported API protocols

Three nonstreaming protocols share one bounded loop, the same two captured-source
tools and the same report validation. A profile `kind` selects the protocol:

| Kind | Protocol | Endpoint | Key |
| --- | --- | --- | --- |
| `api` | [Chat Completions](https://platform.openai.com/docs/api-reference/chat/create) | yours (OpenAI-compatible: Ollama, vLLM, OpenRouter, Azure chat, Gemini compatibility) | `api_key_env`, default `DIFFUSE_API_KEY` |
| `anthropic` | Anthropic Messages (`x-api-key`, `anthropic-version: 2023-06-01`, client tools) | `https://api.anthropic.com/v1/messages` | `ANTHROPIC_API_KEY` |
| `openai` | OpenAI Responses, stateless (`store:false`, reasoning items replayed with their encrypted content) | `https://api.openai.com/v1/responses` | `OPENAI_API_KEY` |

`anthropic` and `openai` need only a model: `diffuse init --kind anthropic --model ID`.
An override endpoint is allowed (a gateway, a proxy), under the same HTTPS-or-loopback
rule. A missing key fails before any source is captured. For `api`, the endpoint must
support function tools, JSON-object output, `max_completion_tokens` and `store:false`
together; model-specific restrictions are errors, not grounds for silently changing
parameters. The final message may be wrapped in a Markdown fence or short prose, but
the JSON inside is still decoded strictly and validated. Prompt caching and extended
thinking are not used deliberately.

Not supported: streaming, Google Gemini's native API, Azure OpenAI's `api-key` header,
and Bedrock or Vertex request signing. Use `kind = "api"` through an OpenAI-compatible
endpoint, or a `command` profile, for those. The two new protocols are implemented from
the providers' documentation and tested against recorded-shape fakes; no live request
has been made.

The initial message includes admitted added-line anchors, file metadata, captured
identity and exclusions. Tools expose only owned in-memory source:

- `read(side, path, start, count)`: base/head only, at most 200 complete text
  lines and 64 KiB per call, with one-based positions and explicit truncation. A
  single line over 64 KiB is never returned; the error names the next `start`.
- `search(side, query, path_prefix)`: literal case-sensitive search, up to 50
  matches/64 KiB, deterministic path order and explicit truncation. A matching line
  over 64 KiB is clipped to 1 KiB and marks the result truncated. Binary files
  are not text-searchable. A prefix narrows paths; it is not a regex or glob.

Paths are exact captured map lookups, never host-path resolution. There is no
shell, arbitrary filesystem, browser, network, plugin, MCP, build or test tool.
Repository content is never executed. Prompt-injection resistance does not rely
on the model obeying a warning: no host-execution capability is present. This
does not prove prompt-injection prevention or semantic review quality.

## Budgets and execution identity

| Flag | Default | Allowed |
| --- | --- | --- |
| `--timeout` | `5m` | `1s`–`1h`, whole seconds |
| `--max-requests` | `12` | `1`–`64` |
| `--max-tool-calls` | `64` | `1`–`512` |
| `--max-completion-tokens` | `4096` | `1`–`16384`, per request |

Capture is separately bounded to one minute in the CLI. Hard protocol limits:
2 MiB per outgoing request, 1 MiB per response, 8 MiB cumulative received bodies,
eight tool calls per completion, 8 KiB tool arguments and JSON depth 64. The
entire request fails explicitly if initial anchors or a later conversation do
not fit; oversized input is not silently presented as fully reviewed. Large
diff pagination is not implemented yet.

Cancellation reaches the HTTP request and source tools. Exhausted budgets,
truncated/refused replies, invalid JSON, duplicate tool-call identities within one
response (reuse across turns is allowed; `stop` with tool calls is treated as a tool
turn for compatible servers) and invalid
identity/evidence/coverage produce failure. There are no automatic repairs or
retries. Invalid tool arguments receive a bounded error, counting toward budget.

The execution profile records requested endpoint/model, adapter version, limits
and a digest covering the prompt, tool schemas and byte budgets, never the API
key. Statistics include request/tool counts, elapsed time, received bytes,
provider-reported model and available token totals. `usage_known:false` means
some usage was unavailable; known totals may be partial. These are not a bill,
an independently verified token meter or a hard currency budget. The profile is
not an attested binary identity. Defaults are implementation limits, not a
measured recommendation for any model.

## Remaining product work

Live provider and agent validation, an egress allowlist, effective repository policy,
history listing/safe resume, GitHub App ingestion, daemon scheduling, publication continuity
and production operations remain on the [full plan](plan.md). This path does not
reduce that scope or claim the self-hosted service is complete.
