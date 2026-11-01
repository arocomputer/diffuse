# Review-first delivery plan

## Product promise

An independently operable, self-hosted reviewer for solo developers and teams.
The operator chooses the agent and credentials. No mandatory Aro endpoint,
entitlement check, paid tier, telemetry, or second provider is required. V2 is
Apache-2.0 and written fresh, with no v1 code.

Prioritize concrete correctness/security defects, evidence, low noise, and
honest execution status. A completed review with no findings is not proof that
the code is correct. Local and GitHub review should share the same review logic.

## Delivery sequence and acceptance

These are implementation checkpoints, not a reduced product definition. Do not
declare the product complete because input capture or a single demonstration
works. Each checkpoint must be real, tested and integrated with the others.

1. **Trustworthy capture and contracts.** Capture local source independently of
   later edits; bind findings to base/head plus workspace/change digests. Handle
   tracked changes and explicit untracked inclusion. Reject unsupported or
   incomplete inputs rather than manufacturing a clean result. The current
   in-memory capture and disclosure are implemented. A delivered workspace
   artifact and proven execution isolation remain.
2. **One real local review.** Compare practical process/auth/structured-output
   interfaces, choose one adapter, and prove a bounded read-only execution
   boundary. Supply diff, guidance and source access, then validate/render its
   result. Implemented: API investigations (three protocols) with captured-only tools,
   and sandboxed agent adapters, behind one contract. Live protocol/quality
   validation and an outbound-network allowlist remain. Acceptance: `diffuse review` genuinely works without a database or
   hosted account, with cancellation, failure reporting and explicit limits.
3. **Measured baseline.** Once one agent works, compare it locally against
   operator-selected labelled changes, including contextual bugs and realistic
   clean changes. Keep private source and evaluator answers out of the repository
   and reviewer workspace; repeat identical-input comparisons. Record valid
   findings, misses, unsupported/duplicate findings, incomplete runs, latency,
   available usage, and full execution profile identity. A second agent/profile
   should demonstrate value before we generalize adapters or recommend it.
   A future `./x evals` command may run these explicit local comparisons; there
   is no such command or committed evaluation dataset today. Do not add a
   success-only placeholder or confuse this with the offline unit suite.
4. **GitHub PR review.** Direct GitHub App auth, signed webhook ingestion,
   durable scheduling, supersession and retry-safe findings/Checks. Introduce
   the minimal PostgreSQL schema with real disposable integration tests.
   Acceptance: repeated deliveries and updates do not publish duplicates or
   findings for obsolete revisions; unresolved findings retain useful continuity.
5. **Practical operations.** Setup, credential management, history, diagnosis,
   upgrades, backups and recovery. Design multi-user authorization before team
   network exposure. Add a dashboard when it improves these workflows.

Do not promise a calendar date or a universal best agent before measurement.
The CLI lives in `src/cli/`; reusable capture, domain and execution logic must
remain outside that command package. Additional consumers get packages when
there is a real need, not speculative service boundaries.

## Deliberately not prerequisites

- Detecting the code author's agent and selecting its opposite.
- Mandatory independent/cross-provider verification.
- Persistent indexes, embeddings, graphs or cross-repository context.
- Automatic fixes/approval, learned rules, general chat or dynamic routing.
- Hosted billing/tenancy, a mandatory relay, or enterprise integration catalogs.

Start with a pinned workspace, diff, repository guidance and bounded search/read
tools. Test indexing, verification and richer policy separately against that
baseline. Keep deterministic tests offline; model evaluations are separate,
explicit, operator-authorized runs. Subscription compatibility must follow the
provider's terms, not assumptions about where the runner happens to execute.

## Core completion checklist

| Area | Required outcome | State |
| --- | --- | --- |
| Change input | Exact committed/working source, deterministic identity, explicit base and coverage semantics | Capture and disclosure implemented in memory; isolated delivery pending |
| Execution | One proven adapter, supported auth, isolated tools/configuration, budgets, cancellation and cleanup | Three API protocols and sandboxed Claude Code/Codex/command adapters implemented, with budgets, cancellation and cleanup; live validation, outbound-network allowlist and macOS/Windows isolation pending |
| Review result | Actionable findings, deterministic validation, deduplication and honest completion state | Bounded agent-output validation and exact dedup rejection implemented; semantic quality/dedup pending |
| CLI | Real review, human/text/JSON output, captured diff excerpts, diagnostics and script exit contracts | Review, `--verify`, `--instructions`, `--publish`, history, `doctor`, `eval`, text/JSON, captured evidence and exit codes implemented; richer diff layout and color pending |
| Configuration | Zero-flag `diffuse review` from user-level profiles; effective repository/path guidance with visible precedence | Profiles, `init`, `settings` and zero-flag `review` implemented; repository guidance and `config [PATH]` pending |
| History | Local review records addressable by ID or commit, `show`/`status`/`list`, and genuinely safe resume | Local records with `show`, `status`, `list`, `prune` and saved-result reuse implemented (see [Where state lives](#where-state-lives)); safe resume pending |
| GitHub | Independent App connection, signed events, durable work, supersession, reruns, retry-safe review/Checks and finding continuity | CI publishing (`review --publish`) implemented; the PostgreSQL job store (CAS, fenced leases) exists for a server that does not; App auth, webhooks, supersession and finding continuity pending |
| Operations | Straightforward install, credentials, access controls, readiness/diagnosis, upgrades, backup/recovery | Development infrastructure, an unrun release workflow, `doctor` and `eval` |

No adapter is the permanent model choice. Adapters and context strategies must fit
the same contracts and earn their defaults through operator-run comparisons. No paid cloud dependency is needed
to complete any core workflow. Release preparation is parked separately; it
must not replace progress on the actual review engine.

## Where state lives

Three places hold state; each owns different data and nothing is duplicated
across them. The test for any new field is who needs it and who may change it.

| Place | Holds | Never holds |
| --- | --- | --- |
| The repository (`main` tree) | Source, docs, migrations for the server store, and optional **review guidance** under `.diffuse/` (rules and instructions as data). | Endpoints, models, credentials, budgets or anything that selects how a review executes. A reviewed change must not be able to alter its own execution. |
| `~/.diffuse/` (override with `DIFFUSE_HOME`) | The operator's execution profiles and CLI preferences (`config.toml`), and local review records (`reviews/`). Created mode `0700`, files `0600`. | Provider keys (they stay in environment variables or a secret manager), full source trees, model transcripts. |
| PostgreSQL | Server-side durable work only: webhook deliveries, review and Check publication state, leases, supersession, finding continuity, shared history for a team. | Anything the local CLI needs to run, show or resume a review. The CLI never opens a database connection. |

Consequences:

- `diffuse review`, `show`, `status`, `list` and `config` work with no database,
  server, account or network beyond the chosen model endpoint.
- The CLI no longer has `--database-env`, `--scope`, `--job-key`,
  `review cancel` or `database migrate`. The jobs schema keeps its tests but is
  reached only by the future server worker.
- A configured server URL (later) makes the same commands read and submit over
  HTTP. Server authentication is separate from provider authentication.
- Repository guidance is read from the **base** revision, not the reviewed
  head, so a change cannot rewrite its own rules. `config PATH` reports each
  rule with its origin file and precedence.

### Local review records

One file per review at `~/.diffuse/reviews/<repo-key>/<head-digest>-<id>.json`,
written atomically (temporary file, then rename) after the report is validated.
A record holds the captured request anchors and identity, the credential-free
profile, exclusions, outcome, report, statistics and timestamps: the same
contents the PostgreSQL job stores today, minus lease and generation fields
that only matter with concurrent workers. Records are confidential source;
`list` shows retention and `prune` removes by age or count. A review of the
same input and profile reuses its record instead of calling the model again
unless `--rerun` is given. Interrupted runs leave a `running` marker that
`status` reports as `interrupted`; a new run starts over until safe resume
exists.

## User configuration

`~/.diffuse/config.toml` holds named execution profiles and CLI preferences.
Precedence, highest first: command-line flag, `DIFFUSE_*` environment variable,
selected profile, built-in default. There is no default endpoint or model; the
first run with no profile fails with a one-line instruction to run
`diffuse init`, which writes a profile. (Implemented. A reachability check in
`init` and a `[display]` section for color arrive with output polish.)
Provider keys are referenced by environment variable name only.

```toml
default_profile = "local"

[profile.local]
endpoint = "http://127.0.0.1:8000/v1/chat/completions"
model = "my-model"
api_key_env = "DIFFUSE_API_KEY"

```

`settings list|get|set|unset|path` read and edit this file. Repository files
never write to or override it.

## Command surface

Target command surface. Implemented today: `review` (profile-based), `--working`,
`--profile`, `--rerun`, `show`, `status`, `list`, `prune`, `init`, `settings`
and `debug capture`; the rest is planned.

| Command | Behavior |
| --- | --- |
| `review` | Committed changes since the default-branch merge-base, with the default profile. No required flags. |
| `review --base REV`, `-b` | Choose the comparison revision. |
| `review --working` | Include staged and unstaged edits; `--include-untracked` adds untracked files. |
| `review --profile NAME` | Select a profile. `--endpoint`/`--model` remain overrides. |
| `review --instructions TEXT` | Extra operator guidance for this run, shown on stderr and part of the saved-review key. Never read from the repository. Implemented. |
| `review --resume` | Only when the run is genuinely resumable with matching input and profile identity. |
| `review --format text\|json`, `--agent` | Terminal text by default; plain text when output is not a terminal; `--agent` is plain text with every finding and evidence item for coding agents. `--color`/`--no-color` and `NO_COLOR` apply. |
| `review show [ID]` | Reopen a record; the latest for `HEAD` when no ID is given. |
| `review status [ID \| --commit SHA]` | Report a record's state with the exit codes below, for hooks and scripts. |
| `review list` | Recent records for this repository. |
| `config [PATH]` | Effective guidance and its origin for the repository or one path. |
| `settings ...`, `init` | See [User configuration](#user-configuration). |
| `debug capture` | The current `capture` diagnostic, moved off the main surface. |

### Exit codes

`review` keeps its table in the [CLI reference](cli.md#exit-codes). `review status` reports the record's state:

| Code | Meaning |
| --- | --- |
| `0` | A completed review exists for the commit; findings do not change this. |
| `1` | No record exists for the commit. |
| `2` | Invalid arguments, not a Git repository, or unresolvable commit. |
| `3` | A review is still running. |
| `4` | The latest review failed or is partial. |
| `5` | The latest review was cancelled or interrupted. |

Completion and findings stay separate: whether a completed review reported
bugs is read from `show --format json`, not from `status`.

## CLI principles

Carried over from the earlier CLI roadmap; they constrain every command above.

- Default review scope is committed changes from the current branch's
  merge-base with the base. Discover the default branch from local Git
  metadata and explain how to choose a base when discovery is ambiguous; never
  fetch silently or assume `main`.
- Capture immutable base and head source. Never use dirty files while claiming
  to review a committed head. Render excerpts from captured source, not a
  re-read of a changed live file.
- Human-readable findings first, plain text when piped, explicit JSON for tools.
  A finding explains a concrete failure and location; no agent chatter.
- Completion and the presence of findings are separate; partial coverage is
  never presented as a clean completed review.
- Diffuse works with no account, service key, origin remote or entitlement.
  Server authentication, when it exists, is separate from provider
  authentication.
- Disclosure controls exist before any provider call, with visible exclusions
  and exact, scoped overrides; resume re-evaluates authorization and captured
  input identity; a failed provider is never silently replaced.
- Deferred until one bounded review works well: automatic updates, autonomous
  fixes and a full terminal UI.

## Cleanup before new features

The first pull request does these; item 3 keeps the CLI import of the worker
until local review records remove the durable mode from the CLI.

1. Replace the stale "default branch is `v1`" instructions in the README,
   CONTRIBUTING and development docs now that `v2` is the default.
2. Move `recordCommand` out of `src/cli/database.go`; it is review history.
3. Rename `src/server` (durable orchestration, no service) until an HTTP
   service exists, and keep the server worker out of the CLI import path.
4. Make `docs/cli.md` the command reference and move the roadmap into this
   plan; remove the duplicate exit-code tables from `configuration.md` and
   `review.md` by linking to one.
5. Accept the review ID before or after its flags, and give each subcommand
   its own `--help`.
6. Escape only control and bidirectional characters in terminal output, not
   all non-ASCII text.
7. Decide `capture`'s fate (see `debug capture` above).

## Delivery order for this work

Separate pull requests targeting `v2`, in this order: (1) cleanup above;
(2) user configuration, `init`, `settings` and zero-flag `review`;
(3) local review records with `show`, `status`, `list` and the PostgreSQL
flags removed from the CLI; (4) `--instructions`, output modes, color and
`status` exit codes; (5) `config [PATH]` with base-revision guidance. Each
keeps `./x check` green and updates the docs it touches.

## Review engine roadmap

Diffuse v2 is written fresh. v1 is not a source for code or design; it is not
consulted, ported or used as a test oracle. Where an old failure category is
worth guarding against (hostile archives, stale results, duplicate delivery),
the check is derived from the requirement and justified in its own terms. The
phases below run in order, and none starts until the one before it can be
measured.

### Phase 1: review quality (measure first)

Today one investigation runs against one endpoint, and nothing re-checks what
it reports. Quality work starts with measurement, not features.

- **Evals.** (Implemented as `diffuse eval`; see [evals](evals.md).) Explicit, operator-authorized comparisons over
  labelled changes kept outside the repository (default `~/.diffuse/evals/`).
  Each case pins a change and lists the true defects (path, line, class), with
  realistic clean changes alongside. Reported per run and per profile: valid
  findings, misses, unsupported or duplicate findings, partial or failed runs,
  latency, available token usage and the profile digest. Identical inputs are
  repeated to expose variance. Never part of `./x check`; no provider calls in CI.
- **Dogfood corpus.** Diffuse reviews its own pull requests; the maintainer
  labels each finding (real, noise, duplicate) and each miss found later.
  Labels feed the eval set. Private source and answers stay out of the repo.
- **Verification pass.** (Implemented as an opt-in agreement check, `--verify`:
  a second independent run on the finding's file must reproduce it or it is
  dropped and counted. A separate verifier prompt and profile are not built.)
  Originally: a second, independent investigation per candidate finding with the
  same bounded tools and a separate prompt, which must confirm the defect with
  captured evidence or the finding is dropped and counted. Whether the verifier uses the same profile or a different one, and
  whether verification is on by default, is decided by the eval results.
- **Semantic deduplication** of findings that describe one defect, with
  exact-line validation unchanged.
- **Severity and confidence** in the report contract, only if the evals show
  they predict validity.
- **Large changes.** Replace the current hard failure at the request ceiling
  with paged, file-grouped investigation and explicit per-file coverage. A
  partially covered change is reported partial, never clean.
- **Prompts versioned** and recorded in the profile digest so a result states
  exactly what produced it.

Acceptance: a recorded baseline for the current adapter, and a verified
change in precision or recall for each feature above, or the feature is removed.

### Phase 2: agents and providers

The execution boundary becomes an interface with one contract: given pinned
input and budgets, return a report that passes the shared validator.

- **Adapter kinds** in a profile, selected by `kind` in `config.toml`. Implemented:
  `api` (Chat Completions), `anthropic` (Messages), `openai` (Responses),
  `claude`, `codex` and `command`, behind `engine.Investigator`, with `diffuse login`,
  a scrubbed environment and a bubblewrap sandbox. Still pending: an egress
  allowlist, isolation on macOS and Windows, and live validation against the
  providers and the vendors' current CLIs.
- **Anthropic Messages and Responses adapters** with native tool use, under the
  same budgets, cancellation and no-retry rules (implemented from the providers'
  documentation; not yet exercised live).
- **External agent adapter** (Claude Code, Codex) using the operator's own
  login or key. Requirements before it ships: the captured workspace is
  delivered as a read-only directory; the process runs with an empty
  environment plus an isolated home and configuration directory, no shell or
  write tools, and no network beyond the provider; vendor flags and version
  floors are verified, not assumed; output is parsed into the same report
  contract; budgets and cancellation kill the process tree. Subscription use
  follows the provider's terms.
- **No silent switching.** An authentication or budget failure fails the run;
  it never falls back to another provider.

Acceptance: the Phase 1 eval set runs unchanged on at least two adapters and
the results are comparable; an isolation test proves the agent process cannot
read outside the workspace or reach other hosts.

### Phase 3: codebase context

More context must earn its place against the Phase 1 baseline.

- **Better tools first:** list files, find symbol definitions and references,
  read the tests that cover a path. All operate on captured copies only.
- **Repository guidance:** `.diffuse/` rules and instructions, read from the
  base revision, surfaced by `config [PATH]` with origin and precedence.
- **Persistent index (optional):** only if tools and guidance leave a
  measurable gap. Stored under `~/.diffuse/index/<repo-key>`, versioned and
  tied to a commit so a stale index is detected, never silently used.

Acceptance: each addition shows an eval gain larger than run-to-run variance,
or it is not kept.

### Phase 4: GitHub pull-request review

**Implemented first, without a server:** `diffuse review --publish` in a CI job posts a
review and a check run using the job's token ([github](github.md)). The server,
webhook and App work below is what remains.

This is where the server and PostgreSQL arrive. It reuses the same engine,
adapters and report validator as the CLI.

- **Direct GitHub App:** installation-token auth, HMAC-validated webhooks,
  delivery deduplication, no mandatory relay or hosted dependency.
- **Durable scheduling** on the existing jobs, leases and supersession store;
  a new push supersedes work on the old head.
- **Publication:** review comments only on captured, validated anchors; a
  Check run with honest outcome (partial and failed are visible, not green);
  idempotent and retry-safe so repeated deliveries never double-post.
- **Interaction:** `@diffuse review` reruns by authorized users; findings keep
  continuity across pushes, with resolved ones not re-raised.
- **Operations:** setup, readiness, history, upgrades, backup and recovery;
  multi-user authorization designed before any network exposure.
- **CLI link:** with a server URL configured, `review show|status|list` read
  from the server; otherwise they stay local.

Acceptance: real disposable-database tests for duplicate deliveries, stale
heads, lease loss and publication retry; a dogfood run on this repository.

### Housekeeping this implies

- `PORTING.md` and the "state which v1 failure cases informed a port" rule are
  retired (done); v1 is a historical branch, not a reference.
- Phase gates go in the completion checklist above as each phase starts.
