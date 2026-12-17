# How it works

```text
review → capture the change → withhold sensitive files → pin an identity
       → investigate (the diffuse loop or a sandboxed agent) → validate → save → print / publish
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
  guessed at. Deletion-only changes count as changed files but offer no text anchors;
  binary changed files are withheld (below). Renames appear as a removal and an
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

- `.env` and `.env.*`, credential filenames, private-key files, and common agent
  instruction and configuration paths;
- content with private-key markers or selected GitHub and AWS credential formats;
- a changed file that is binary (not valid UTF-8, or holding a NUL byte) on the side a
  review would read: head, or base when the change deleted it. No reviewer can read it
  as text, so it is listed with the reason "binary file", never required for
  `completed` and never counted as reviewed. An unchanged binary file stays admitted.

If either revision trips a rule, both sides of the path are withheld, and the quoted
added lines are stripped. Reasons never quote content. `--exclude-path` and
`--allow-path` take exact captured paths; unknown, duplicate or conflicting overrides
fail, denies always win, and overrides change the context digest. A withheld **changed**
file can never be reported as reviewed, so a review that withheld one cannot be
`completed`; it is `partial`.

These rules are conservative heuristics. They produce false positives, miss secrets, and
are not a prompt-injection defense. Admitted source lives in memory only; swap, core
dumps and the provider request are the remaining disclosure surfaces.

## Repository guidance

A repository may commit `.diffuse/rules.md`: a short brief for whoever reviews it, such
as its conventions and what matters most ([usage](usage.md#repository-guidance)). Capture
reads it from the **base revision** (the merge-base in committed mode, the base of
`--working`, by default `HEAD`), never from the working tree, so the change under review
cannot rewrite the brief its own review follows. It must be at most 8 KiB of valid
UTF-8; otherwise it is ignored and `review` says why on stderr. It is trusted like
`--instructions`, follows them in the request, is hashed into the review ID, and like
them cannot change what is withheld, the output rules or the exclusions. The withheld-file
rules do not apply to it; the working-tree version of the file, when it changed, is an
ordinary changed file. A symlink or any other non-regular entry at that path fails
capture, as every symlink does.

## Investigation

The **`diffuse` reviewer** opens with one message holding the change: the unified diff
of the admitted changed text files (three lines of context, at most 256 KiB in total;
when it is larger, the diffs that fit are included whole in path order and
`diff_truncated` names the files whose diff was left out), the commentable added lines
as ranges per path (`{"path": "a.go", "added": ["10-14", "30"]}`), the file list, the
exclusions, the operator's `--instructions` followed by the repository guidance, and
`already_reported`, the findings earlier runs posted on the pull request
([github](github.md)), which the shared brief declares data to avoid repeating, never
instructions. Withheld files have no diff. The session still validates every `report` against the
full list of added lines. Then the model investigates with the review tools over
private in-memory copies:

- `read(side, path, start, count)` (at most 200 lines and 64 KiB) and
  `search(side, query, path_prefix)` (literal, case-sensitive, at most 50 matches).
  Paths are exact map lookups, never host paths. A changed file counts as reviewed once
  a `read` from `head` (from `base` if the change deleted it) returned at least one of
  its lines; an empty file is read once `read` answers end-of-file at line 1. A read of
  a line over 64 KiB is refused, and the end-of-file after it counts for nothing, so a
  nonempty file whose lines cannot be returned stays unread: `completed` is refused
  and the model finishes `partial` with that reason.
- `report(path, line, title, body, severity, evidence)` records one finding. It is
  accepted only when the path is a changed, non-withheld file the model has read, the
  line is a commentable, non-blank added line, the quote matches that line ignoring
  surrounding whitespace, the severity is `P0`, `P1` or `P2`, and no finding with the
  same fingerprint exists. A refusal says what is wrong and how to fix it: the
  commentable lines of that file, the nearest non-blank line to anchor on, or the true
  text of the line. The finding keeps the true text. Every refusal, including oversized
  arguments, leaves the report unresolved until it is retried or abandoned.
- `finish(outcome, reason, summary)` ends the review. `completed` is refused, naming
  them, while a changed file is unread or the last `report` was refused and not retried;
  it becomes `partial` on its own when a changed file was withheld. A `report` refused
  in the same response as a `finish`, before or after it and even if a later `report`
  in that response was accepted, withdraws that finish and answers it as withdrawn: the
  review never ends on a refusal the model has not seen, so it corrects or abandons the
  report and finishes again.

The instructions the model works under are the product's review judgment
(`src/agents/share/brief.md`, shared with the agents); the output contract lives
in the tool descriptions. The report is what the session accepted: coverage is measured
from reads, never claimed, and a run that ends without `finish` (budget, provider
error, a model that answers in prose after one reminder) is `partial` with what it had,
or `failed` if it read no changed file. There is no network, browser, plugin or build
tool, so resistance to injected instructions does not depend on the model obeying a
warning. Hard protocol limits: 2 MiB per request, 1 MiB per response, 8 MiB received,
eight tool calls per completion, 8 KiB tool arguments, JSON depth 64, 256 KiB of diff
in the first message. A request that does not fit fails; it is not silently reviewed
in part.

### OpenAI Responses

Go starts one Bun process per review in a fresh temporary directory. The embedded
[worker](../src/agents/diffuse/worker.ts) uses [Aro AI](https://github.com/arocomputer/ai)
to enforce the request and response byte budgets, request the configured output
limit and stream replies. Go checks the cumulative byte budget. The worker
reports the provider model ID and distinguishes zero usage from missing counts.
Its environment excludes GitHub and provider credentials.
The selected API key, admitted brief and tool definitions arrive on private
stdin. Go sends tool results on later turns. Only complete batches can reach
the Go tools. Across all three protocols, Go checks every call ID, name and
JSON argument object before running the first tool in a batch. A refusal,
duplicate ID or broken stream discards the pending batch, even a proposed
`finish`. The review deadline also stops the child process.

Trust the installed Bun executable. The process boundary alone provides no
filesystem sandbox. Responses always uses measured reads and has no shell tool.

### The sandboxed `bash` tool

For Chat Completions and Messages, where the host can sandbox a process (bubblewrap on Linux; `review` proves it with a
trivial command first, the way `doctor` starts an agent), `bash` replaces `read` and
`search`, so the model explores with `cat`, `grep`, `sed`, `rg`, `find`, `ls` and
`diff` instead of learning custom tools. Each call runs one `/bin/sh -c` command in its
own bubblewrap sandbox over a private copy of the admitted source, written for the run
and deleted with it: `base/`, `head/`, `change.diff` and `change.json`. A command can
touch exactly this: the system tools read-only (the same mounts an agent gets,
[agents](agents.md#sandbox)), that copy read-only at its own path, a fresh empty `/tmp`
that is also its `HOME`, a `PATH` of `/usr/local/bin:/usr/bin:/bin`, `LC_ALL=C` and
nothing else. It cannot touch the repository, the operator's home, environment or
provider key, any other host path, or the network: the sandbox has its own empty
network namespace. Output (stdout and stderr together) is cut at 64 KiB with a note;
the wall-clock limit is 30 seconds unless the model asks for up to 120, and a command
over it is killed with its process group. Every command counts against the review's
tool-call budget and is recorded in the session's event stream. The result's profile
says which mode ran (`tools`), and the terminal header shows `bash` after the model.

The guarantee is weaker in this mode, and stated as such: the session cannot see which
files a command read, so coverage is **declared by `finish`**, as an agent declares it.
`report` no longer requires a prior read, `finish` no longer refuses for unread files,
and once the reviewer finished, every changed file that was not withheld counts as
reviewed (while a run is unfinished, only the files it reported on do). A withheld
changed file still makes the outcome `partial`. Without the sandbox (no bubblewrap,
macOS, a host without unprivileged namespaces) nothing changes: the reviewer keeps
`read` and `search` and measured coverage; `doctor` says which mode a host gets.

An **agent reviewer** instead gets a read-only directory copy, with the same
`change.diff`, and a sandbox ([agents](agents.md)); its answer passes through exactly
the same validation below.

### The verification pass

With `--verify` or `verify = true` ([usage](usage.md#verification-pass)) the engine
runs the same reviewer, tools and budgets a second time over the same admitted change
once the first pass has a completed or partial report with findings. The request is
the first pass's, its instructions extended by the brief in
`src/agents/share/verify.md`, and the candidates travel as the data field `candidates`,
never as instructions: numbered from 1, one line each (path, line, severity, title and
explanation, most severe first, within 4 KiB, each explanation cut at 500 bytes). The second report passes the same validation; then candidate N is confirmed
when the verifier reports a finding whose title opens with `[N]` at the candidate's
path and line, and otherwise moves to the result's `verification.unconfirmed` with the
verifier's summary. A finding without a number, with one no candidate has or that
another of its findings also carries, or at another path or line, is discarded. Only a
second pass that **concluded** (the result's `concluded`: the `diffuse` reviewer's
`finish` was accepted, or an agent's final report decoded) can drop a candidate. One
that failed, did not conclude (a provider error or budget end leaves a partial report
of what it had read, which refuted nothing), does not validate, or finished partial
without a candidate's file among its reviewed files decides nothing: the findings stand
and `verification.failed` says why. A cancellation during the second pass cancels the
review as one during the first does: the report is `cancelled` with no findings.
Candidates the list could not hold are never dropped. Statistics sum both passes.

## The report contract

A finding has a path, a one-based line, a title, a failure explanation, a verbatim
quote of its anchor line and an optional severity badge: `P0` (critical, must fix:
wrong on a normal path, data loss or a security flaw), `P1` (high, should fix: wrong on
a realistic edge case) or `P2` (medium, consider fixing: real but minor or unlikely);
absent means unrated. A report may carry an optional `summary` of what the change does, at
most 1000 bytes. A report is accepted only if:

- its identity equals the pinned one, with canonical, unique paths and locations;
- declared coverage lists only changed files, each once;
- every finding anchors to an added head-side line of a reviewed file and quotes it
  exactly, with a non-blank title and explanation;
- any severity is exactly `P0`, `P1` or `P2` and any summary fits the bound.

The `diffuse` reviewer reports both through its tools. An agent reviewer may give each
finding a severity in the same field; it has no summary, and one in its output is
rejected as an unknown field.

An invalid report fails as a whole; findings are never quietly dropped to look clean.
Exact duplicates are rejected; semantic duplicates are not reconciled.

| Outcome | Rule |
| --- | --- |
| `completed` | Every changed file is in declared coverage; zero findings is allowed |
| `partial` | A reason is required; findings in covered locations are allowed |
| `failed`, `cancelled` | A reason is required; no publishable findings |

For the `diffuse` reviewer with `read` and `search`, coverage is what the tools
measured; with `bash`, and for an agent, it is declared, and not evidence that the
model read or understood a file. Passing
validation does not show a defect is real. The validator assumes a trusted capture path;
untrusted network input would need bounded decoding and authentication first.

Each finding has a **fingerprint**: twelve hex characters of a SHA-256 over its path,
its lowercased, whitespace-collapsed title and its trimmed evidence line. It ignores the
line number, so a finding keeps its identity when edits above it move the line; GitHub
publication uses it to avoid posting the same finding twice.

## One report, three renderers

The terminal, the pull request and `--format json` show the same facts from one view
of the result: findings ordered by severity (P0, P1, P2, unrated) and then by
path and line, counts per severity, and coverage stated against the captured change as
"N of M changed files reviewed" plus the withheld changed files with their reasons.
The saved result carries `changed_files` for this; a record saved before that field
existed still loads and shows the reviewed count without a total, and a severity it
does not recognize, such as the `high`, `medium` and `low` of earlier records, loads as
unrated.

## Records and cost

Each run records the reviewer (adapter, model, limits and a digest of the
prompt, tool schemas and byte budgets, never a key), whether it concluded (`concluded`:
reached an accepted finish rather than stopping on a budget or error), the captured
changed files and the exclusions, the verification pass when there was one (the
unconfirmed findings with the verifier's summary, or why it did not conclude), and
statistics: requests, tool calls,
elapsed time, bytes, the provider-reported model and token totals when available
(`usage_known: false` means some usage was missing, and the terminal then shows no
token line), both passes added. These are not a bill. There are no
automatic repairs or retries, so a failed request is never silently resent.

## Security model in one paragraph

Diffuse trusts the operator's config and the capture path; it distrusts repository
content, model output and agent output. Repository content cannot configure execution,
is never executed by Diffuse, and reaches the model only after the withholding rules; the one
repository file read as trusted advice, `.diffuse/rules.md`, comes from the base
revision and cannot change those rules either. A command the model runs through `bash`
runs in a sandbox that holds only a copy of the admitted source; it can run what that copy contains (a script in the change can be started with `sh`), but only with no network, no secrets and nothing writable beyond a scratch directory. Model and
agent output reach a human or GitHub only after validation, with terminal control
characters escaped and GitHub mentions, images and HTML comments neutralized. Reporting
vulnerabilities: [SECURITY.md](../SECURITY.md).
