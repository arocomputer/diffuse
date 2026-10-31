# Local model review

`diffuse review` uses the shared engine, not an independent CLI implementation.
It captures source, applies disclosure rules, runs a bounded model investigation
over in-memory admitted source and validates the report. Optional PostgreSQL
[jobs/history](storage.md) add persistence, show/status and cancellation. There
is no required database, hosted account, safe resume, external-agent process or
GitHub publication yet.
The implementation is tested offline; no useful-quality or live compatibility
claim follows from fake protocol responses.

## Choose an endpoint explicitly

```sh
./bin/diffuse review --base origin/v2 \
  --endpoint http://127.0.0.1:8000/v1/chat/completions --model YOUR_MODEL
```

The URL is the **full Chat Completions URL**, not a base URL. HTTPS is required
except for literal loopback HTTP (`127.0.0.1` or `[::1]`, not a DNS name).
URL credentials, query strings and fragments are rejected. No default provider,
model inference, automatic proxy, redirect, retry or fallback exists. A failed
request is not silently resent, avoiding unknown duplicate provider charges.

Set `DIFFUSE_API_KEY` through your shell environment or secret manager when
needed, or select a different variable with `--api-key-env NAME`. Do not put keys
in arguments, URLs, `.env` files used by tests, images or tracked configuration.
The CLI does not read provider credential files or support subscription login.
API authentication is separate from eventual external-agent subscription support.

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
captured added-line evidence, not a live-file reread. Control/non-ASCII characters
are escaped for terminal safety. `--format json` emits the validated report,
execution profile digest, statistics and exclusions. Model chatter, raw provider
errors, credentials and source transcripts are not printed or retained.

| Exit | Meaning |
| --- | --- |
| `0` | Completed with no findings; not proof the code is safe |
| `1` | Completed with findings |
| `2` | Invalid arguments or execution configuration; no model request |
| `3` | Preparation, provider, budget, output, validation or output failure |
| `4` | Partial review, whether or not it has findings |
| `130` | Cancelled by interrupt/termination |

Optional `--database-env NAME --scope SCOPE --job-key KEY` records the same
workflow durably. JSON then includes `job_id` and `superseded`; a superseded
historical result returns `4`, including when a retried delivery's job has since
been superseded. A superseded job without a stored result is a conflict (`3`). Stored IDs can be inspected with
`review show/status/cancel`, whose successful-inspection exits are separate.

Failed/cancelled reports contain no publishable findings. Partial output requires
a reason and cannot claim excluded-file coverage. Invalid model output fails as
a whole; findings are not silently dropped to manufacture clean completion.
Exact duplicate findings are rejected; semantic deduplication remains future work.
Source-containing output is still confidential. Capture failures can precede
the availability of an identity/report and are reported on stderr.

## Supported API protocol

The adapter implements nonstreaming text
[Chat Completions](https://platform.openai.com/docs/api-reference/chat/create):
system/user messages, function `tools` and tool-result messages, JSON-object
output mode, `max_completion_tokens`, `store:false`, and one completion choice.
The endpoint must support these fields together. Model-specific restrictions
are errors, not grounds for silently changing parameters. Local-server API
compatibility varies; test your chosen model/server. There is no Responses,
Anthropic Messages, streaming, OAuth or vendor CLI adapter yet.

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

Live operator-selected protocol/quality validation, external-agent and supported
subscription adapters, verified process isolation, effective repository policy,
history listing/safe resume, GitHub App ingestion, daemon scheduling, publication continuity
and production operations remain on the [full plan](plan.md). This path does not
reduce that scope or claim the self-hosted service is complete.
