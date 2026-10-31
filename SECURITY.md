# Security

## Private reporting

Report vulnerabilities to **security@aro.computer**. Do not use public issues
for exploit details, credentials or proprietary
code. Include the revision, OS/architecture, command/deployment, affected boundary,
minimal reproduction and expected impact. Sanitize capture manifests and logs.

V2 is pre-release development software, not ready for production or untrusted
agent execution. There is no published v2 release/support matrix or bug bounty.
Do not infer a response-time SLA from these reporting instructions.

## Implemented controls

- Local Git/source capture uses bounded reads, confined root file access,
  explicit source-path/mode validation, and owned source copies.
- Symlinks, unsupported index entries, conflicts and over-limit input fail
  rather than being silently omitted as if coverage were complete.
- Git children do not inherit credential-bearing environment or directory/index
  overrides. Hooks, filesystem monitors, filters, external diffs, text converters,
  lazy fetches and replacement objects are not used for capture.
- Reports must match the full captured identity and validated changed locations.
  Partial, failed and cancelled outcomes cannot be relabelled clean completion.
- The image is non-root. Its runtime test uses read-only root, no network,
  dropped capabilities, no-new-privileges and disposable writable tmpfs.

These statements concern capture/packaging, not a proven agent sandbox. See
[capture limits](docs/capture.md) and [validation contracts](docs/contracts.md).

## Current limitations and data handling

Captured source is confidential input. Tracked secrets are **not** automatically
removed. The CLI manifest quotes changed lines; source copied for diffing can
remain in temporary storage after a forced kill or host failure. Private temp
permissions and normal cleanup do not provide encrypted storage or guaranteed
erasure. Review output before sharing it, and secure the host/temp volume.

Capture is not an atomic filesystem transaction. It detects some concurrent
changes, not every possible cross-file race. Source maps are mutable trusted Go
data, not a signed transport. Evidence/coverage checks do not prove a claimed
defect is real or that an agent understood every file.

No agent, provider authentication, source-disclosure policy, remote API, database
store, webhook/publication path, archive transport or multi-user authorization
exists yet. No source is intentionally uploaded by the current capture command.

## Requirements before agent or network exposure

Treat source, diffs, repository configuration, webhooks and agent output as
untrusted. Do not execute repository-supplied code simply to inspect it.

- Implement visible sensitive-source exclusions and scoped operator overrides
  before provider calls. Source destinations must remain operator-controlled.
- Isolate agent processes with verified OS/platform boundaries, explicit tools,
  budgets, cancellation, cleanup and safe configuration discovery. Tool
  allowlists and container YAML alone are not proof of containment.
- Keep SCM/database/operator authority out of agent execution. Give provider
  credentials only to the execution boundary that needs them. No Docker socket,
  key in process arguments, credential-bearing image layer or secret in logs.
- Bound and validate remote decoding/artifacts, archive member types, paths,
  expansion sizes and identity before materializing source.
- Authenticate events/users, authorize repository access, deduplicate deliveries,
  recheck supersession and make publication retries safe. Design multi-user
  access before exposing a team server.
- Preserve migration integrity, backup/recovery and immutable artifact identity
  when those components are implemented.

Do not promise prompt-injection prevention through delimiters, exfiltration
prevention through a provider-domain allowlist, or secure erasure through
filesystem deletion. Telemetry and updates must not become hidden network calls.
