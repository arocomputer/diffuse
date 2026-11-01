# How it works

```text
review → capture the change → withhold sensitive files → pin an identity
       → investigate (API loop or sandboxed agent) → validate → save → print / publish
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
- **`--working`.** An exact base (default `HEAD`) against staged and unstaged tracked
  work; `--include-untracked` adds non-ignored untracked files. Ignored files stay out.
- **Limits.** 2,000 files per side, 4 MiB per file or Git output, 64 MiB of captured
  bytes, one minute. Over-limit input fails; it is never truncated. Symlinks,
  submodules, sparse and skip-worktree entries and conflicts fail rather than being
  guessed at. Binary and deletion-only changes count as changed files but offer no text
  anchors. Renames appear as a removal and an addition.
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

- `.env` and `.env.*`, credential filenames, private-key files, and common agent
  instruction and configuration paths;
- content with private-key markers or selected GitHub and AWS credential formats.

If either revision trips a rule, both sides of the path are withheld, and the quoted
added lines are stripped. Reasons never quote content. `--exclude-path` and
`--allow-path` take exact captured paths; unknown, duplicate or conflicting overrides
fail, denies always win, and overrides change the context digest. A withheld **changed**
file can never be reported as reviewed, so a review that withheld one cannot be
`completed`; it is `partial`.

These rules are conservative heuristics. They produce false positives, miss secrets, and
are not a prompt-injection defense. Admitted source lives in memory only; swap, core
dumps and the provider request are the remaining disclosure surfaces.

## Investigation

An **API profile** gives the model the admitted anchors, file list and exclusions, plus
two tools over private in-memory copies: `read(side, path, start, count)` (at most 200
lines and 64 KiB) and `search(side, query, path_prefix)` (literal, case-sensitive, at
most 50 matches). Paths are exact map lookups, never host paths. There is no shell,
filesystem, network, browser, plugin or build tool, so resistance to injected
instructions does not depend on the model obeying a warning. Hard protocol limits: 2 MiB
per request, 1 MiB per response, 8 MiB received, eight tool calls per completion, 8 KiB
tool arguments, JSON depth 64. A request that does not fit fails; it is not silently
reviewed in part.

An **agent profile** instead gets a read-only directory copy and a sandbox
([agents](agents.md)); its answer passes through exactly the same validation below.

## The report contract

A finding has a path, a one-based line, a title, a failure explanation and a verbatim
quote of its anchor line. A report is accepted only if:

- its identity equals the pinned one, with canonical, unique paths and locations;
- declared coverage lists only changed files, each once;
- every finding anchors to an added head-side line of a reviewed file and quotes it
  exactly, with a non-blank title and explanation.

An invalid report fails as a whole; findings are never quietly dropped to look clean.
Exact duplicates are rejected; semantic duplicates are not reconciled.

| Outcome | Rule |
| --- | --- |
| `completed` | Every changed file is in declared coverage; zero findings is allowed |
| `partial` | A reason is required; findings in covered locations are allowed |
| `failed`, `cancelled` | A reason is required; no publishable findings |

Declared coverage is not evidence that a model read or understood a file, and passing
validation does not show a defect is real. The validator assumes a trusted capture path;
untrusted network input would need bounded decoding and authentication first.

## Records and cost

Each run records the execution profile (adapter, model, limits and a digest of the
prompt, tool schemas and byte budgets, never a key) and statistics: requests, tool calls,
elapsed time, bytes, the provider-reported model and token totals when available
(`usage_known: false` means some usage was missing). These are not a bill. There are no
automatic repairs or retries, so a failed request is never silently resent.

## Security model in one paragraph

Diffuse trusts the operator's profile and the capture path; it distrusts repository
content, model output and agent output. Repository content cannot configure execution,
cannot be executed, and reaches the model only after the withholding rules. Model and
agent output reach a human or GitHub only after validation, with terminal control
characters escaped and GitHub mentions, images and HTML comments neutralized. Reporting
vulnerabilities: [SECURITY.md](../SECURITY.md).
