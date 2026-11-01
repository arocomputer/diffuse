# Diffuse v2 documentation

Start with [the project README](../README.md). This documentation describes the
v2 working tree; it is not a declaration that every change is already released
or published. Proposed interfaces are labelled explicitly.

## Current capability map

| Area | Implemented now | Not implemented yet |
| --- | --- | --- |
| CLI | Profiles (`init`, `settings`, `doctor`), review with local history (`show`, `status`, `list`, `prune`), `--verify`, `--instructions`, `--publish`, `eval`, text/JSON | Safe resume, `config [PATH]`, repository guidance |
| Change input | Bounded capture, base discovery, identities, anchors, disclosure filtering and in-memory admitted source | Durable artifact transport and external-process isolation |
| Findings | Identity/location/evidence/coverage checks and exact-duplicate rejection | Proof of defect validity, publication, continuity, semantic deduplication/verification |
| Agents | Chat Completions, Anthropic Messages and OpenAI Responses loops; Claude Code, Codex and command agents in a bubblewrap sandbox | Live validation, outbound-network allowlist, macOS/Windows isolation, measured model choice |
| Quality measurement | Deterministic tests, `diffuse eval`, a small shared corpus, the agreement check | A live-model baseline and a larger labelled corpus |
| Server/data | PostgreSQL job store, CAS generations, fenced leases, validated completion, checksummed migrations | HTTP API, daemon, GitHub ingestion/publication, multi-user authorization |
| Infrastructure | Go checks, docs/pin/license checks, security tools, native container CI, an unrun release workflow | A first release, production operations |

## Reference map

| Read | For |
| --- | --- |
| [Development](development.md) | Checkout, prerequisites, all `./x` commands and audit tools |
| [Testing](testing.md) | Offline tests, runtime checks, CI gates, evaluation boundaries |
| [Capture](capture.md) | Current diagnostic command, identity, limits and sensitive-source caveats |
| [Report contract](contracts.md) | Data model, validation, coverage and outcome semantics |
| [Preparation](preparation.md) | Shared backend, disclosure rules and limitations |
| [Pull requests in CI](github.md) | `review --publish`, the workflow, what is posted and its limits |
| [Evaluating quality](evals.md) | Labelled cases, `diffuse eval`, precision/recall and the agreement check |
| [Agents](agents.md) | Bring your own Claude Code, Codex or command; environment, sandbox and limits |
| [Local review](review.md) | Supported API protocol, operator setup, tool boundaries and execution budgets |
| [Server job store](storage.md) | PostgreSQL schema, migrations, lease/retry semantics and limits (not used by the CLI) |
| [Architecture](architecture.md) | Package responsibilities, dependencies and trust boundaries |
| [CLI reference](cli.md) | Implemented commands, flags and the single exit-code table |
| [Delivery plan](plan.md) | CLI direction, state placement, milestones, acceptance criteria and deferred work |
| [Development deployment](deployment.md) | Native/container builds and optional local database |
| [Configuration](configuration.md) | Implemented flags/env, precedence and absent configuration surfaces |
| [Repository policy](repository.md) | Branches, required checks, dependency maintenance and release boundaries |
| [Releasing](releasing.md) | Version tags, artifacts, verification and what is undecided |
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
