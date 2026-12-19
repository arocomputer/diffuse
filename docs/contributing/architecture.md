# Architecture

How a review works inside, and the limits and contracts the code keeps to. The
[user guides](../README.md) say how to use it.

```text
review → capture the change → withhold sensitive files → pin an identity
       → investigate → validate → save → print / publish
```

Everything before "investigate" is deterministic and makes no model call, which is why
`review --dry-run` can show it all.

## Capture

Capture reads Git without modifying your index or object database, in an allowlisted
environment with no hooks, filters, filesystem monitors, lazy fetches or external diffs.
For each committed tree, one `git cat-file --batch` process streams blobs in
listing order. Capture checks each object ID, type and size before allocating
the file and rejects incomplete or unexpected output.

- **Committed work (default).** Reads every file from committed objects, never the index
  or worktree, so staged, unstaged and untracked edits cannot leak into either the
  changed files or the surrounding context. The comparison starts at the unique
  merge-base of `HEAD` and the base, so unrelated base updates are not attributed to
  you. With no `--base`, exactly one locally recorded remote `HEAD` must exist; ambiguity
  needs an explicit base. Nothing is fetched and no branch name is guessed.
- **`--working`.** An exact base (default `HEAD`) against staged, unstaged and new
  non-ignored files. The owner execute bit determines the Git mode of a regular file.
- **Limits.** Capture allows 2,000 files per side, 64 MiB in total and one
  minute to finish. Each file, tree listing, index listing and patch has a
  4 MiB limit. Over-limit input fails. Capture also fails on symlinked
  parent directories, submodules, sparse and skip-worktree entries and conflicts.
  Deletion-only changes have anchors on the base revision. Renames appear as a
  removal and an addition.
- Capture is not an atomic filesystem transaction: it fails on per-file changes and
  `HEAD`/index movement it observes, but stop writers during capture when cross-file
  consistency matters. It targets Linux/POSIX.

The result is a **change identity**: base and head Git IDs plus SHA-256 digests of the
captured workspace (paths, modes, bytes), of the canonical change data, and of the
admitted context. `HEAD` alone cannot identify dirty edits; a report must match all five
fields. A match binds data; it is not a signature or proof of correctness.

## What is withheld

Diffuse filters both revisions before any provider sees source. Operators can
restrict disclosure. The base repository can add [exclusions](../guidance.md#context-files)
but cannot relax these protections. By default Diffuse withholds

- symlinks on either revision, even with `--allow-path`. Capture uses the
  link text for identity without opening the destination.
- `.env` and `.env.*`, credential filenames such as `auth.json`, private-key files, and common agent
  instruction and configuration paths, including private `.diffuse/` data outside
  scoped review instructions,
- content with private-key markers or selected GitHub and AWS credential formats;
- a changed file that is binary (not valid UTF-8, or holding a NUL byte) on either
  revision. The reviewer cannot inspect both versions as text. The file is listed
  with the reason "binary file", never required for
  `completed` and never counted as reviewed. An unchanged binary file stays admitted.

If either revision trips a rule, both sides of the path are withheld, and the quoted
changed lines are stripped. Reasons never quote content. `--exclude-path` and
`--allow-path` take exact captured paths; unknown, duplicate or conflicting overrides
fail, denies always win, and overrides change the context digest. A withheld **changed**
file can never be reported as reviewed, so a review that withheld one cannot be
`completed`; it is `partial`.

These rules are conservative heuristics. They produce false positives, miss secrets, and
are not a prompt-injection defense. Admitted source lives in memory only; swap, core
dumps and the provider request are the remaining disclosure surfaces.

## Repository guidance

Diffuse reads `.diffuse/AGENTS.md` from the base revision, the merge base in
committed mode or the selected base for `--working`. Directory rules such as
`api/.diffuse/AGENTS.md` apply to admitted changes under that directory. The
root takes priority, then directory rules in path order. The combined limit is
8 KiB of UTF-8 including directory names. Invalid or oversized rules are skipped
with a diagnostic. Disclosure applies to both revisions before the reviewer
receives any guidance. See [repository context](../guidance.md#project-rules) for scoped
references, exclusions and linked checkout authorization.
Local runs also accept [personal rules and scoped decisions](../guidance.md#personal-rules).
The review ID includes these inputs, previous findings, verification mode,
the selected site and the video URL when set.

## Investigation

The review brief lists admitted changes with their Git modes on each revision,
the number of withheld changes, operator instructions, base guidance, prior
findings and changed line ranges. Each range belongs to `added` on head or
`removed` on base. The local report retains the full exclusions.

The first request includes up to 32 KiB of numbered patch rows. For up to
200 changed lines, the initial diff includes context and newline markers
like a named `diff`. For larger changes, it fits up to 1,600 changed rows
in the same space. A plus sign marks a head line and a minus sign marks a
base line. Use a named diff to check context or final newlines. Only complete
rows delivered to the provider count as evidence. The initial inspection
costs no tool call. One 3 KiB allowance covers ranked locations, scoped
references, linked tree prefixes and Go hints. The reviewer can use
`search` in `paths` mode to discover the remaining readable files. Each
frozen revision indexes its paths and text eligibility once in memory.

The Go analysis parses admitted head files in changed Go directories, starting with changed
files (256 KiB per file, 2 MiB total). Hints can identify changed functions,
returns, switch cases, direct callers and tests. A changed Go error branch
that returns only `nil` can point to a caller where a failed operation may
look like a successful empty result. Up to three pairs show
an assignment on a changed line alongside an `if` condition in another file
that uses the same variable and field names. Diffuse skips multiple
matching writes. Unrelated types can share names, and aliases or different
variable names can hide a connection. Hints grant no coverage or citation
credit. Independent verification omits the additional Go branch hints.

The reviewer has five core tools over the same frozen source. Local and PR reviews
can also receive `recheck`. The optional [browser tool](../browser.md) uses a
separate live test site. It grants no evidence toward changed-line coverage.

- `diff(path, start, count)` pages through a file's patch, including omitted
  patches. Start at row 1 and follow the returned `start`. Each row shows base
  and head line numbers and a change marker. A dash in a number column means
  the line is absent on that side. Hunk separators and missing-newline
  markers do not count as source rows. With an empty path and `start=1`,
  the tool returns unread additions and removals across files in patch
  order. Repeating this call in a batch yields successive pages. Use a
  named path to see surrounding context, newline markers or earlier rows.
- `read(side, path, start, count)` reads numbered lines on `base` or `head`.
  Both `read` and `diff` return up to 200 rows and 64 KiB of source per call.
  Reads copy only the requested rows. Searches scan the captured bytes and
  copy only matching windows into the result.
  If one row exceeds the limit, skipping it leaves that row unreviewed.
- `search(side, query, path_prefix, mode, context, offset)` matches admitted text in
  path order. Use `paths` with context 0 to find readable paths by substring.
  An empty query lists all readable files, 50 per page. Paths grant no evidence.
  A search miss cannot rule out a definition in a withheld file. Use `literal`, `regex` (Go syntax) or `symbol`. Symbol mode
  matches identifier tokens in Go, skipping comments and strings. Other files
  use word boundaries. Use `references` with a query such as `lib/math.go#Sum` or
  `metrics.py#average` to find uses of a function. Go lookup uses parsed scopes,
  package names, imports and the closest admitted `go.mod`. It also follows one
  local binding such as `lookup := position` or `var lookup = position` to
  calls like `lookup(items, key)`. It stops at a reassignment or address-taking
  in source order. Search also follows a single-return Go forwarding function
  in the declaration file. Use `file.go#Type.Method` for method declarations,
  interface members and candidate selectors. Go also tracks uses of named
  types across packages. Verify receivers and signatures manually.
  Python lookup follows simple relative imports, aliases and qualified calls,
  including `file.py#Class.method`. TypeScript and JavaScript lookup follows
  named and default relative imports, aliases and one level of re-exports.
  These are navigation candidates. Check the source for shadowing, dynamic
  dispatch, build tags and control flow. Optional [Code mode](../settings.md#experimental-code-mode)
  lets the reviewer filter a page of search results.
  Start with offset 0. A page holds up to 50 matching lines, 200 lines in all
  and 64 KiB of paths and source. Continue at the returned offset. Context 0
  finds locations only. Context 1–8 merges overlapping windows, prints the path
  once per file and marks matches with `>`. A bare `@@` separates nonadjacent
  windows. Complete window lines count as reads. Previews clipped at 1 KiB
  require a separate read before they can serve as evidence.
- `report(side, path, line, title, body, severity, evidence, support)` records
  a finding on an inspected addition or removal. The quote must match the
  nonblank line ignoring surrounding whitespace. Diffuse saves the original
  text. For a claim about another file, cite an inspected nonblank head line
  in `support` where the caller passes the input or uses the result.
  Otherwise use `null`. A Go citation requires a parseable file and an
  expression starting on that physical line inside a function body or a
  value initializer. Diffuse appends the checked citation to the explanation. A quote mismatch returns the
  captured line as a JSON string for retry. A same-file citation is refused
  with a reminder to use `null`. Duplicate fingerprints are refused.
- `recheck(index, status, path, line, evidence, reason)` is available when
  `already_reported` contains earlier PR findings. Indices start at 1. Quote
  a previously inspected head line and explain why the issue is `fixed` or
  `persists`. The report retains the previous description and current evidence.
  Any unverified entry requires a partial outcome.
- `finish(outcome, reason, new_findings, title, summary)` accepts `completed` only after every
  admitted addition and removal has been inspected. Empty or mode-only changes
  require a read of the file, on base if deleted. A refusal lists the first
  missing lines by path and side. Use `partial` with a reason for incomplete
  work. Withheld changes automatically make the result partial. When multiple
  files are withheld, the reason gives their count and the coverage section
  lists the paths. The finding count must match accepted new reports,
  including reports accepted earlier in the same batch. Rechecks are separate.
  This check cannot verify the accuracy of a free-text title or summary.

The worker keeps the brief and numbered diff stable across requests so a
provider can reuse their prefix. The file list and changing progress reminders
follow that prefix. On the Messages protocol, the cache marker precedes
these temporary blocks. Cache hits depend on the provider.

The initial diff and visible source results share a 64 KiB history budget.
The worker keeps the latest batch even when it alone exceeds that budget.
It can keep earlier pages that fit after shortening overlapping reads,
provided the original tool results also fit in 64 KiB. Otherwise it keeps
the initial diff if it fits alongside the latest batch and replaces older
tool results with reread notices as needed.
Calls, result IDs, refusals and decisions remain intact. A `read` can
refer back to complete lines still visible in the initial diff, a search,
a diff or another read on the same file and revision.
It restores the text if the earlier copy leaves the history. Go retains
measured coverage. The full request byte limit still applies.

A turn can execute up to eight calls. In a batch of reads, searches or
diffs, extra calls receive individual refusals and count against the tool
budget. Oversized batches that mix in decisions or browser actions, or
exceed the remaining tool budget, stop the review before execution.
When a validated batch contains five or more independent reads and
searches, Diffuse runs up to four at once.
Smaller batches run serially to avoid scheduling overhead. Diffuse records evidence and
returns results in call order. Diff pages, browser calls and decisions run
serially. Decisions based on new tool results must wait until a later turn.
Multi-file reviews get current coverage and remaining
time, request and tool budgets on each turn. The harness recommends unread
pages and tracks outstanding rechecks. Repeated line counts include reads,
diffs and search context on the same revision. Once the reviewer has seen
all admitted changes and answered all rechecks, it can keep inspecting
fresh evidence. If both of the last two source batches reread
at least as many lines as they added and the latest added no new lines,
the next turn offers only decision tools. Both batches must include actual
overlap. Browser reviews retain their full tool set.
The reviewer should finish partial if a material question remains. If it
repeats the last batch exactly after gaining no evidence, Diffuse stops
with a partial result.
The harness asks for a final decision with two
average turns left or 20% of the time budget left (up to one minute for the
percentage rule), whichever comes first. Only the current reminder is sent.
The provider may still run past the deadline.

After a prose-only response, the reviewer gets one reminder with coverage
and the accepted count. Chat Completions also requires a tool call on the
next turn. A second prose-only reply ends the loop. Reports are processed
before the single allowed finish. A refused report blocks finishing that
turn and the reviewer can retry or abandon it.

On interruption, coverage includes only the initial diff and tool results
sent in requests that got a provider reply or bytes of a model stream.
An HTTP error body earns no coverage.
The run retains confirmed findings in a partial report if any changes were
inspected. Otherwise it fails.

The [review instructions](../../src/harness/brief.md) define what to investigate.
No tool runs repository code or contacts an external service. Protocol limits
are 2 MiB per request, 1 MiB per response, 8 MiB received, eight tool
executions per completion, 8 KiB of tool arguments and JSON depth 64.

### Provider worker

Go starts one Bun process per model session in a fresh temporary directory. The embedded
[worker](../../src/harness/worker.ts) uses [Ai](https://github.com/arocomputer/ai)
to enforce the request and response byte budgets, request the configured output
limit where supported and stream replies. Go checks the cumulative byte budget. The worker
reports the provider model ID and distinguishes zero usage from missing counts.
For animated or verbose text reviews, the worker can also return a short preview of
the public assistant text from a completed turn. Reasoning blocks stay out
of the preview. This adds no provider requests or prompt tokens. Diffuse
does not save the preview in review history or tool logs.

The worker environment excludes GitHub and provider credentials.
The selected API key or short-lived ChatGPT access token, admitted brief and
tool definitions arrive on private stdin. A separate Bun process handles
[ChatGPT sign-in](../providers.md#chatgpt), renewal and revocation.
Only that process receives the renewable token from Go. Go sends tool results on later turns. Only complete batches can reach
the Go tools. Across all three protocols, Go checks every call ID, name and
JSON argument object before running the first tool in a batch. A refusal,
duplicate ID or broken stream discards the pending batch, even a proposed
`finish`. The review deadline also stops the child process.

After a temporary connection failure, early stream end, temporary rate
limit or service error such as HTTP 503, the same worker can resume a turn
up to twice. Diffuse waits one second and then two seconds unless the
provider specifies `Retry-After`. An attempt must fit the remaining request
budget and its delay must fit the review deadline. Cancellation stops the wait.
Invalid credentials, explicit quota exhaustion, refusals, malformed tool
calls and local byte limits stop the turn.

The worker retains the brief, completed responses and tool results. It drops
the interrupted reply and sends a fresh progress note with coverage, accepted
finding count, outstanding rechecks and the remaining budget. The note applies
only to this attempt. Recovery never reruns completed tools or changes models.
An interrupted first request has no previous tool results to resume from.

Trust the installed Bun executable. The process boundary alone provides no
filesystem sandbox. All three protocols use the same Go tools over
captured source. None provides a shell.

When [verification](../reviews.md#get-a-second-opinion) is enabled, the second
session receives up to 32 KiB of candidate findings and must reassess them
with fresh citations. A failed or incomplete second pass retains the findings
and makes the review partial. Both sessions contribute to the usage totals.
With a [separate verifier](../models.md#a-second-opinion), use
`verification.profile` and `verification.stats` for its model and usage.
Subtract its token counts from the top-level totals before pricing the first
session.

## The report contract

A finding has a path, a one-based line, a title, a failure explanation, a verbatim
quote of its anchor line and a severity. `P1` covers most material regressions.
`P0` requires demonstrated critical impact such as irreversible loss, unauthorized
access or a widespread outage. `P2` covers limited impact. Older findings without
a severity display as unrated.

At finish, the reviewer describes the submitted change in a single-line `title`
of at most 80 characters and a `summary` of one to three sentences (1000 bytes
maximum). Older and interrupted reports may lack these fields. Validation checks
the following conditions.

- its identity equals the pinned one, with canonical, unique paths and locations;
- declared coverage lists only changed files, each once;
- every finding quotes an inspected head addition or base removal
  exactly, with a non-blank title and explanation;
- any severity is exactly `P0`, `P1` or `P2`, titles fit on one line (up to 120
  characters for findings) and any summary fits the bound.

An invalid report fails as a whole; findings are never quietly dropped to look clean.
Exact duplicates are rejected; semantic duplicates are not reconciled.

| Outcome | Rule |
| --- | --- |
| `completed` | Every changed file is in declared coverage; zero findings is allowed |
| `partial` | A reason is required; findings in covered locations are allowed |
| `failed`, `cancelled` | A reason is required; no publishable findings |

Coverage reflects complete lines delivered in the initial diff or by inspection tools. Partly inspected files
are listed separately in `partial_files` and cannot count toward completion. It cannot prove understanding. Passing
validation does not show a defect is real. The validator assumes a trusted capture path;
untrusted network input would need bounded decoding and authentication first.

Each finding has a **fingerprint**: twelve hex characters of a SHA-256 over its removal marker (if any), path,
its lowercased, whitespace-collapsed title and its trimmed evidence line. It ignores the
line number, so a finding keeps its identity when edits above it move the line; GitHub
publication uses it to avoid posting the same finding twice.

## One report, multiple views

The terminal, PR and Markdown renderers derive their counts from the same
report available as JSON. They show findings in severity order (P0, P1, P2,
unrated), then by path and line. Coverage shows how many changed files the
reviewer inspected, the partial count and why any changed files were withheld.
Local diff excerpts use the admitted patch, matched by path, side, line and
evidence. Windows stop at hunk boundaries. They stay out of model prompts,
JSON output and GitHub publication. GitHub supplies native diff context inline.
The saved result carries `changed_files` for this; a record saved before that field
existed still loads and shows the reviewed count without a total, and a severity it
does not recognize, such as the `high`, `medium` and `low` of earlier records, loads as
unrated.

## Records and cost

[History](../reviews.md#reopen-a-review) groups local rechecks by their original
review ID and GitHub runs by PR URL. Per-checkout records retain the
repository label, branch, base, capture mode, exclusions, personal-input
opt-out and provider for navigation and rechecks. Reopening reads the saved
result. Rechecking captures fresh code and filters prior findings against
the current disclosure policy.

Each run records the reviewer (adapter, model, limits and a digest of the
prompt, tool schemas and byte budgets, never a key), whether it concluded (`concluded`:
reached an accepted finish rather than stopping on a budget or error), the captured
changed files, exclusions, requests, tool calls,
elapsed time, bytes, the provider-reported model and token totals when available
(`usage_known: false` means some usage was missing, and even `--verbose` then omits the
token line). JSON keeps any reported usage, including counts from a provider
that stopped at an output limit. A broken stream can incur charges without
reporting usage.

In `stats`, `prompt_tokens` includes both `cached_input_tokens` and
`cache_write_tokens`. Subtract these two counts before applying the regular
input rate. The cache fields appear only for nonzero counts reported by
the provider. An absent field can also mean the provider omitted that detail.

`requests` includes retries. When a turn resumes, `retries` counts the extra
requests and `retry_usage` shows their share of the totals. Its own
`usage_known` covers only those extra requests. An optional verification pass
contributes to both the review totals and the retry subtotal.

## Saved reviews

Each review is a private file at `~/.diffuse/sessions/<checkout>/<id>.json`. The ID includes the
captured change, reviewer and verifier profiles, instructions, repository rules, personal rules,
feedback, approved context and prior PR findings. Surrounding whitespace in instructions
is ignored. For an unchanged completed review, the interactive CLI offers to open
the saved result. Running it again replaces that record. Scripts always run the review.

If two runs with the same ID overlap, the first owns the record and log. The second prints a
warning and still returns its result without saving. Reviews of different inputs can run
concurrently. A saved `running` record reads as `interrupted` after its process exits. If history
fails, the review continues and reports the error. Beside each record, `<id>.log` keeps up to
64 KiB of recent tool events. An initial `…` marks a truncated log. Feedback and videos persist
when the 50-review limit deletes a record.

Feedback is limited to 4,000 bytes of paths and reasons per review, newest first, for matching
admitted text changes. The model never receives the earlier code or explanation. Local rechecks are
limited to 4 KiB of earlier descriptions, and share a finding only if its original path is
available in the disclosed base or head.

## Provider protocols

The `diffuse` reviewer speaks three protocols, chosen by the provider. They share one
bounded loop, the same review tools and the same report validation. Endpoints
must be HTTPS or literal loopback HTTP. Diffuse rejects URL credentials,
queries, fragments and redirects. It uses no proxy or fallback provider.
Missing credentials stop the run before any model request.

On a temporary provider error or an interrupted stream, Diffuse can
[resume the current turn](#provider-worker) up to twice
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

A review also stops at 48 model requests or 256 tool calls. Other API-key models default
to 4,096 completion tokens per turn. For `deepseek-v4.1-flash` on OpenCode Go,
Diffuse requests low reasoning effort and up to 8,192. Reasoning and tool calls share that limit.

## Credentials

Each hosted entry in `auth.json` uses the form `{"openai":{"api_key":"…"}}`. Diffuse keeps its
own file and never reads Ask’s credentials. The file uses mode `0600` and its directory `0700`,
and both are written atomically. `diffuse login --migrate` normalizes older `type` and `key`
entries and imports separate `auth-<provider>.key` files. It verifies the combined store before
removing the originals. If two different keys exist for one provider, it stops and leaves both.

Login checks before prompting and before saving that every enclosing repository ignores the
directory and credential files. Tracked files are refused even if an ignore rule matches them.
A malformed key or HTTP 401 gets up to three attempts. Cancellation, network errors and failed
checks leave the old entry intact.

Login and online checks use fixed provider URLs. OpenCode Go checks three usage windows and
OpenRouter checks key usage. For the other supported services, the model list must reject an
anonymous request before Diffuse sends a key. A restricted key may lack permission to list models.

ChatGPT uses [Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source).
Reviews renew expiring tokens under a lock, and an older pending sign-in cannot overwrite a newer
session. Logout requests revocation and clears local tokens even if revocation cannot be confirmed.
It retains the host ID, client ID and account identifier for the next sign-in. Uninstalling with
`--all` removes those too.

## Environment

Git runs with an allowlisted environment, an isolated temporary `HOME`, no global or system
configuration and no ambient `GIT_*` overrides. `PATH` locates Git and Bun. `TMPDIR` affects where
captured source is briefly written for diffing. It is removed on normal exit, but a crash can leave
files behind. The CLI never loads `.env`. `DIFFUSE_RELEASE_URL` overrides the API base URL that
`diffuse update` checks (default `https://api.github.com`). Offline tests use a literal loopback
HTTP server.

## The updater

Only canonical `v0.MINOR.PATCH` versions are compared, numerically. The updater never
downgrades. A development or unsupported build gets an explicit manual-install message;
an unstamped source build or `go install` build is never replaced automatically.
`diffuse version` continues to show a release stamp, a recorded Go module version, or `dev`.

For an eligible archive installation, the updater downloads this platform's archive and
`SHA256SUMS` from the same release, checks SHA-256, extracts only the regular binary into a
temporary file beside the executable with the old binary's permission bits (keeping it
executable), syncs it, renames it atomically over the old binary, then syncs the directory.
Downloads require HTTPS (literal loopback HTTP is accepted for tests), redirects require
HTTPS, metadata and checksum manifests are limited to 1 MiB each, and archives and binaries
to 128 MiB each. A checksum mismatch fails and leaves the old binary untouched.

The CLI does **not** verify the release's attestation. Checksums detect corruption;
manual [attestation verification](development.md#releasing) authenticates the archive to
the release workflow. An install run through a symlink (the binary or any parent
directory, as found from the command you ran and `PATH`), a path that does not match the
running executable, known system/package-manager directories, Go installations and
unwritable directories get a manual update notice and exit `0`. In a terminal,
the notice links to the release. Piped output includes the installation commands.
Use the original package manager for its installations; no privilege escalation is attempted.

## Security model in one paragraph

Diffuse trusts the operator's config and the capture path; it distrusts repository
content and model output. Repository content cannot configure execution.
The source tools read captured data without running the checkout. The browser
can execute pages served by a separately selected site. Its observations and
videos are outside source filtering. For repository inputs, root and
directory guidance comes from the base revision and cannot change those rules either.
Live updates are unverified. The CLI escapes terminal control characters in
both live updates and results. Diffuse validates reports before publishing and
neutralizes GitHub mentions, images and HTML comments. See [SECURITY.md](../../SECURITY.md)
to report a vulnerability.
