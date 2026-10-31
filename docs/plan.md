# Review-first delivery plan

## Product promise

An independently operable, self-hosted reviewer for solo developers and teams.
The operator chooses the agent and credentials. No mandatory Aro endpoint,
entitlement check, paid tier, telemetry, or second provider is required. V2's
open-source license remains a maintainer decision; v1 reuse rights still apply.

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
   in-memory capture, disclosure and private base/head materialization are
   implemented. Durable artifact transport and proven execution isolation remain.
2. **One real local review.** Compare practical process/auth/structured-output
   interfaces, choose one adapter, and prove a bounded read-only execution
   boundary. Supply diff, guidance and source access, then validate/render its
   result. An API investigation with captured-only tools and CLI wiring is now
   implemented; live protocol/quality validation and external-agent process
   isolation remain. Acceptance: `diffuse review` genuinely works without a database or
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
| Change input | Exact committed/working source, deterministic identity, explicit base and coverage semantics | Capture, disclosure and private workspace implemented; isolated delivery pending |
| Execution | One proven adapter, supported auth, isolated tools/configuration, budgets, cancellation and cleanup | API loop/header auth/captured tools/limits implemented; live validation, external-agent adapters and process isolation pending |
| Review result | Actionable findings, deterministic validation, deduplication and honest completion state | Bounded agent-output validation and exact dedup rejection implemented; semantic quality/dedup pending |
| CLI | Real review, human/text/JSON output, captured diff excerpts, diagnostics and script exit contracts | API-backed review, text/JSON, captured evidence and exit codes implemented; richer diff layout pending |
| Configuration | Effective repository/path policy with visible precedence and operator-controlled execution profiles | Pending |
| History | Persisted input/result identity, show/status and genuinely safe resume | PostgreSQL input/profile/result persistence, show/status/cancel implemented; listing and safe resume pending |
| GitHub | Independent App connection, signed events, durable work, supersession, reruns, retry-safe review/Checks and finding continuity | Durable jobs, generation CAS and lease fencing implemented; GitHub-specific ingestion/auth/publication/continuity pending |
| Operations | Straightforward install, credentials, access controls, readiness/diagnosis, upgrades, backup/recovery | Development infrastructure only |

The first adapter does not determine the permanent model choice. Additional
adapters and context strategies must fit the same contracts and earn their
defaults through operator-run comparisons. No paid cloud dependency is needed
to complete any core workflow. Release preparation is parked separately; it
must not replace progress on the actual review engine.
