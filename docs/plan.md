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

1. **Trustworthy capture and contracts.** Capture local source independently of
   later edits; bind findings to base/head plus workspace/change digests. Handle
   tracked changes and explicit untracked inclusion. Reject unsupported or
   incomplete inputs rather than manufacturing a clean result. The current
   in-memory capture/manifest is implemented; durable read-only agent workspace
   materialization and a source-disclosure policy are still needed.
2. **One real local review.** Compare practical process/auth/structured-output
   interfaces, choose one adapter, and prove a bounded read-only execution
   boundary. Supply diff, guidance and source access, then validate/render its
   result. Acceptance: `diffuse review` genuinely works without a database or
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
