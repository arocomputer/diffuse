# How it works

```text
review → capture the change → withhold sensitive files → pin an identity
       → investigate → validate → save → print / publish
```

Everything before "investigate" is deterministic and makes no model call, which is why
`review --dry-run` can show it all.

## Capture

Capture reads Git without modifying your index or object database, in an allowlisted
environment with no hooks, filters, filesystem monitors, lazy fetches or external diffs.

- **Committed work (default).** Reads every file from committed objects, never the index
  or worktree, so staged, unstaged and untracked edits cannot leak into either the
  changed files or the surrounding context. The comparison starts at the unique
  merge-base of `HEAD` and the base, so unrelated base updates are not attributed to
  you. With no `--base`, exactly one locally recorded remote `HEAD` must exist; ambiguity
  needs an explicit base. Nothing is fetched and no branch name is guessed.
- **`--working`.** An exact base (default `HEAD`) against staged, unstaged and new
  non-ignored files. Ignored files stay out.
- **Limits.** 2,000 files per side, 4 MiB per file or Git output, 64 MiB of captured
  bytes, one minute. Over-limit input fails; it is never truncated. Symlinks,
  submodules, sparse and skip-worktree entries and conflicts fail rather than being
  guessed at. Deletion-only changes have anchors on the base revision.
  Changed binary files are withheld (below). Renames appear as a removal and an
  addition.
- Capture is not an atomic filesystem transaction: it fails on per-file changes and
  `HEAD`/index movement it observes, but stop writers during capture when cross-file
  consistency matters. It targets Linux/POSIX.

The result is a **change identity**: base and head Git IDs plus SHA-256 digests of the
captured workspace (paths, modes, bytes), of the canonical change data, and of the
admitted context. `HEAD` alone cannot identify dirty edits; a report must match all five
fields. A match binds data; it is not a signature or proof of correctness.

## What is withheld

Before any provider sees source, both revisions are filtered by a policy the operator
controls, never the repository:

- `.env` and `.env.*`, credential filenames such as `auth.json`, private-key files, and common agent
  instruction and configuration paths, including private `.diffuse/` data outside
  the rules files,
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

Diffuse reads `.diffuse/rules.md` from the base revision, the merge base in
committed mode or the selected base for `--working`. Directory rules such as
`api/.diffuse/rules.md` apply to admitted changes under that directory. The
root takes priority, then directory rules in path order. The combined limit is
8 KiB of UTF-8 including directory names. Invalid or oversized rules are skipped
with a diagnostic. Disclosure applies to both revisions before the reviewer
receives any guidance. A change to a rules file appears as ordinary source and
cannot replace the guidance for its own review.
Local runs also accept [personal rules and scoped decisions](usage.md#personal-rules-and-feedback).
The review ID includes these inputs, previous findings, verification mode,
the selected site and the video URL when set.

## Investigation

The first message includes the admitted file list, exclusions, operator instructions,
base guidance, prior findings and changed line ranges by path. Each range belongs
to `added` on head or `removed` on base. Whole unified diffs with three lines of
context fit into a 32 KiB preview in path order. The `diff_truncated` list names
omitted patches. Preview text alone earns no coverage.

The reviewer has five core tools over the same frozen source. Local and PR reviews
can also receive `recheck`. The optional [browser tool](browser.md) uses a
separate live test site. It grants no evidence toward changed-line coverage.

- `diff(path, start, count)` pages through a file's patch, including omitted
  patches. Start at row 1 and follow the returned `start`. Each row shows base
  and head line numbers and a change marker. A dash in a number column means
  the line is absent on that side. Hunk separators and missing-newline
  markers do not count as source rows.
- `read(side, path, start, count)` reads numbered lines on `base` or `head`.
  Both `read` and `diff` return up to 200 rows and 64 KiB of source per call.
  If one row exceeds the limit, skipping it leaves that row unreviewed.
- `search(side, query, path_prefix, mode, context, offset)` matches text in
  path order. Use `literal`, `regex` (Go syntax) or `symbol`. Symbol mode
  matches identifier tokens in Go, skipping comments and strings. Other files
  use word boundaries. Use `references` with a query such as `lib/math.go#Sum` or
  `metrics.py#average` to find uses of a function. Go lookup uses parsed scopes,
  package names, imports and the closest admitted `go.mod`. It also follows one
  local binding such as `lookup := position` or `var lookup = position` to
  calls like `lookup(items, key)`. It stops at a reassignment or address-taking
  in source order. Search also follows a single-return Go forwarding function
  in the declaration file. Use `file.go#Type.Method` for method declarations,
  interface members and same-named selectors. Verify the receiver manually.
  Python lookup recognizes simple imports and aliases. TypeScript and TSX
  lookup follows named relative imports, including aliases and `.js` specifiers.
  It uses lexical matching and cannot resolve arbitrary re-exports or shadowing.
  Check each candidate against the caller. The search cannot resolve control
  flow, build tags, dynamic dispatch, Python shadowing or indirect imports.
  Start with offset 0. A page holds up to 50 matching lines, 200 lines in all
  and 64 KiB of paths and source. Continue at the returned offset. Context 0
  finds locations only. Context 1–8 merges overlapping windows and marks matches
  with `>`. Complete window lines count as reads. Previews clipped at 1 KiB
  require a separate read before they can serve as evidence.
- `report(side, path, line, title, body, severity, evidence, support)` records
  a finding on an inspected addition or removal. The quote must match the
  nonblank line ignoring surrounding whitespace. Diffuse saves the original
  text. For a claim about another file, cite a previously inspected head line
  in `support` using its path and line. Otherwise use `null`. The citation is
  checked and appended to the explanation. A quote mismatch returns the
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
  work. Withheld changes automatically make the result partial. The count
  must match accepted new reports, including reports accepted earlier in the
  same batch. Rechecks are separate. This check cannot verify the accuracy of
  a free-text title or summary.

The worker keeps a 192 KiB budget for source tool output. It preserves the
entire latest batch even if that batch alone exceeds the budget. It replaces
older source results with explicit reread notices, keeping the calls, result
IDs, refusals and decisions intact. The Go session retains measured coverage.
The full request byte limit still applies.

A turn can batch inspections. Decisions must wait for the results in a later
turn. After a prose-only response, the reviewer gets one reminder with
coverage and the accepted count. Chat Completions also requires a tool call
on the next turn. A second prose-only reply ends the loop. Reports are processed before the single allowed finish. A refused report
blocks finishing that turn and the reviewer can retry or abandon it. Near the
request or tool limit, the reviewer receives the remaining budget and coverage
counts. Interruption retains confirmed findings in a partial report if any
changed lines or changes without hunks were inspected. Otherwise the run fails.

The [review instructions](../src/harness/brief.md) define what to investigate.
No tool runs repository code or contacts an external service. Protocol limits
are 2 MiB per request, 1 MiB per response, 8 MiB received, eight calls per
completion, 8 KiB of tool arguments and JSON depth 64.

### Provider worker

Go starts one Bun process per model session in a fresh temporary directory. The embedded
[worker](../src/harness/worker.ts) uses [Ai](https://github.com/arocomputer/ai)
to enforce the request and response byte budgets, request the configured output
limit where supported and stream replies. Go checks the cumulative byte budget. The worker
reports the provider model ID and distinguishes zero usage from missing counts.
Its environment excludes GitHub and provider credentials.
The selected API key or short-lived ChatGPT access token, admitted brief and
tool definitions arrive on private stdin. A separate Bun process handles
[ChatGPT sign-in](configuration.md#chatgpt-subscription), renewal and revocation.
Only that process receives the renewable token from Go. Go sends tool results on later turns. Only complete batches can reach
the Go tools. Across all three protocols, Go checks every call ID, name and
JSON argument object before running the first tool in a batch. A refusal,
duplicate ID or broken stream discards the pending batch, even a proposed
`finish`. The review deadline also stops the child process.

Trust the installed Bun executable. The process boundary alone provides no
filesystem sandbox. All three protocols use the same Go tools over
captured source. None provides a shell.

When [verification](usage.md#rechecking-and-verifying) is enabled, the second
session receives up to 32 KiB of candidate findings and must reassess them
with fresh citations. A failed or incomplete second pass retains the findings
and makes the review partial. Both sessions contribute to the usage totals.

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

Coverage reflects complete lines returned by inspection tools. Partly inspected files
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
The saved result carries `changed_files` for this; a record saved before that field
existed still loads and shows the reviewed count without a total, and a severity it
does not recognize, such as the `high`, `medium` and `low` of earlier records, loads as
unrated.

## Records and cost

Each run records the reviewer (adapter, model, limits and a digest of the
prompt, tool schemas and byte budgets, never a key), whether it concluded (`concluded`:
reached an accepted finish rather than stopping on a budget or error), the captured
changed files, exclusions, requests, tool calls,
elapsed time, bytes, the provider-reported model and token totals when available
(`usage_known: false` means some usage was missing, and the terminal then shows no
token line). These are not a bill. There are no
automatic repairs or retries, so a failed request is never silently resent.

## Security model in one paragraph

Diffuse trusts the operator's config and the capture path; it distrusts repository
content and model output. Repository content cannot configure execution.
The source tools read captured data without running the checkout. The browser
can execute pages served by a separately selected site. Its observations and
videos are outside source filtering. For repository inputs, root and
directory guidance comes from the base revision and cannot change those rules either. Model output reaches a human or GitHub only after validation, with terminal control
characters escaped and GitHub mentions, images and HTML comments neutralized. Reporting
vulnerabilities: [SECURITY.md](../SECURITY.md).
