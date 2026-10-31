# Diffuse v2 documentation

Start with [the project README](../README.md). This documentation describes the
v2 working tree; it is not a declaration that every change is already released
or published. Proposed interfaces are labelled explicitly.

## Current capability map

| Area | Implemented now | Not implemented yet |
| --- | --- | --- |
| CLI | Help, version, temporary local `capture` diagnostic | Agent-backed `review`, history, status, resume, settings |
| Change input | Bounded in-memory base/worktree capture, content identities, added-line anchors | Committed-only public review mode, durable agent workspace, disclosure policy |
| Findings | Deterministic identity/location/evidence/coverage checks | Proof of defect validity, publication, continuity, semantic verification |
| Agents | No provider calls | Execution adapter, authentication handling, isolation, budgets |
| Evaluations | Three synthetic inputs with separate expectations | Realistic labelled corpus, agent runs, scoring harness |
| Server/data | Optional development PostgreSQL image setup | API, queue, application schema, migrations, multi-user authorization |
| Infrastructure | Go checks, local docs/pin checks, security tools, native container CI | Product releases, signing/provenance/SBOM distribution, production operations |

## Reference map

| Read | For |
| --- | --- |
| [Development](development.md) | Checkout, prerequisites, all `./x` commands and audit tools |
| [Testing](testing.md) | Offline tests, runtime checks, CI gates, evaluation boundaries |
| [Capture](capture.md) | Current diagnostic command, identity, limits and sensitive-source caveats |
| [Report contract](contracts.md) | Data model, validation, coverage and outcome semantics |
| [Architecture](architecture.md) | Package responsibilities, dependencies and trust boundaries |
| [Proposed CLI roadmap](cli.md) | Intended review interface; not current command help |
| [Delivery plan](plan.md) | Milestones, acceptance criteria and deliberately deferred work |
| [Development deployment](deployment.md) | Native/container builds and optional local database |
| [Configuration](configuration.md) | Implemented flags/env, precedence and absent configuration surfaces |
| [Repository policy](repository.md) | Branches, required checks, dependency maintenance and release boundaries |
| [Evaluations](../evals/README.md) | Synthetic cases, hidden expectations and comparison discipline |
| [V1 porting map](../PORTING.md) | Reference behaviors and tests, not a mechanical rewrite checklist |
| [Contributing](../CONTRIBUTING.md) | Development workflow and contribution expectations |
| [Security](../SECURITY.md) | Private reporting, current controls and unresolved requirements |
| [Agent guidance](../AGENTS.md) | Durable instructions for coding agents in this repository |

## Documentation rules

- Document observable behavior, prerequisites and failure modes together.
- Keep current CLI behavior in capture/configuration docs and proposed commands
  in the roadmap. Do not present examples of future commands as working commands.
- Link to the authoritative detail instead of copying tables across pages.
- Update docs with code changes and run `./x docs`. It checks local file links,
  not anchors, external websites, code-block correctness or implementation truth.
- Do not publish confidential examples, competitor comparisons or performance
  claims unsupported by measurements. Preserve required licensing/attribution.
