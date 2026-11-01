# Security

## Private reporting

Report vulnerabilities to **security@aro.computer**. Do not use public issues
for exploit details, credentials or proprietary
code. Include the revision, OS/architecture, command/deployment, affected boundary,
minimal reproduction and expected impact. Sanitize capture manifests and logs.

V2 is pre-release development software, not ready for production. The `diffuse`
reviewer has the review tools over the captured source (read, search, report, finish)
and no network tool; where bubblewrap works, a `bash` tool replaces read and search and
runs each command in a sandbox holding only a copy of the admitted source, with no
network ([how it works](docs/how-it-works.md#the-sandboxed-bash-tool)). External agents (Claude Code
and Codex) run in a read-only copy with a scrubbed environment and, by
default, a bubblewrap sandbox with unrestricted outbound network; see
[agents](docs/agents.md) for what is and is not isolated. The only hosted piece is the GitHub App's endpoints at `api.aro.computer/diffuse`, which the CLI never contacts and which never receive source code, findings, model keys or agent sign-ins. There is no published v2
release/support matrix or bug bounty.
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
- Shared preparation (`engine`) filters both source revisions with exact operator
  overrides, strips withheld quotes, and prevents excluded-file coverage claims.
  Admitted source is held as captured in-memory copies; no workspace is written.
- The `diffuse` reviewer exposes no host-file or network tool; its `bash` tool, where
  offered, runs inside bubblewrap with every namespace unshared, the system mounts and
  a private copy of the admitted source read-only, a fresh `/tmp`, a fixed `PATH` and
  no operator environment or provider key, bounded to 64 KiB of output and 120
  seconds, killed with its process group. `report` accepts a finding only on a real
  added line it quotes exactly. HTTP endpoints are explicitly selected;
  redirects/proxies/retries/fallbacks are disabled. Provider keys are header-only;
  requests, responses, tools and time are bounded.
- Repository guidance (`.diffuse/review.md`) is read from the base revision only,
  bounded to 8 KiB of text, and cannot change disclosure, validation or exclusions.
- Agent reviewers run on a read-only copy of the admitted files with a scrubbed
  environment and a private `HOME`, bounded output and time, and the whole process
  group killed on timeout or cancellation. On Linux they run inside bubblewrap on an
  allowlist of mounts: system directories and selected `/etc` entries read-only, the
  agent's own home read-only with only its state directory (`.claude` or `.codex`) and
  the run's output and temp directories writable, so the launcher in that home cannot be
  swapped out, the agent's executable directory read-only, with every path
  symlink-resolved first, and fresh `/proc`, `/dev` and `/tmp`; other host paths are
  absent. The agent's
  own answer is accepted only after the same validation as a `diffuse` answer.
  Outbound network is unrestricted, and macOS and Windows have no sandbox.
- Posted GitHub text has mentions, images, media and iframe tags and HTML comments
  neutralized; markers that suppress a repeat or locate the summary are trusted only on
  comments by the publisher's own bot login; and publication refuses a review of any
  commit other than the pull request head.

These statements describe what the code does and tests, not a proven agent sandbox. See
[how it works](docs/how-it-works.md) for the capture limits and validation contract.

## Current limitations and data handling

Captured source is confidential input. Tracked secrets are **not** automatically
removed. `review --dry-run` and saved reviews quote changed lines; source copied for diffing can
remain in temporary storage after a forced kill or host failure. Private temp
permissions and normal cleanup do not provide encrypted storage or guaranteed
erasure. Review output before sharing it, and secure the host/temp volume.

Capture is not an atomic filesystem transaction. It detects some concurrent
changes, not every possible cross-file race. Source maps are mutable trusted Go
data, not a signed transport. Evidence/coverage checks do not prove a claimed
defect is real or that an agent understood every file.

No remote service API, webhook server, archive transport or multi-user
authorization exists. No source is intentionally uploaded by `review --dry-run`. The
`review` command (and the `./x evals` tool) intentionally send admitted source to the selected
model endpoint or agent, and `review --publish` posts findings to a GitHub pull
request with the job's own token. Its heuristics can miss secrets, and provider retention policy
is not enforced by local validation. See [how it works](docs/how-it-works.md).
Saved reviews under `~/.diffuse/reviews` store source-bearing anchors and findings,
not full trees or keys. Protect that directory and its backups.

## Requirements before agent or network exposure

Treat source, diffs, repository configuration, webhooks and agent output as
untrusted. Do not execute repository-supplied code simply to inspect it.

- Use shared preparation's visible exclusions and scoped operator overrides
  before provider calls. Its heuristics are not complete secret detection;
  source destinations must remain operator-controlled. See
  [how it works](docs/how-it-works.md#what-is-withheld) for the implemented rules and limitations.
- Isolate external agent processes with verified OS/platform boundaries, explicit tools,
  budgets, cancellation, cleanup and safe configuration discovery. Tool
  allowlists and container YAML alone are not proof of containment.
- Keep SCM/database/operator authority out of agent execution. Give provider
  credentials only to the execution boundary that needs them. No Docker socket,
  key in process arguments or secret in logs.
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
