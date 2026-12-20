# Security

## Private reporting

Report vulnerabilities to **security@aro.computer**. Do not use public issues
for exploit details, credentials or proprietary
code. Include the revision, OS/architecture, command/deployment, affected boundary,
minimal reproduction and expected impact. Sanitize capture manifests and logs.

V2 is pre-release development software, not ready for production. The `diffuse`
reviewer has the review tools over the captured source (read, search, diff, report, finish and PR rechecks)
and has no shell. The optional [browser tool](docs/browser.md) drives a
user-selected loopback site. Its pages can execute scripts and their visible
contents may reach the provider. Use synthetic data and isolate the site,
browser and network. Recordings are local unless you host them separately.
Local reviews never contact the App service. The opt-in [machine watcher](docs/machine.md)
uses `api.aro.computer/diffuse/github/token` for a repository-scoped bot token.
With repositories connected, `doctor --online` also tests that exchange and revocation.
The local activity snapshot includes PR titles and model IDs.
Keep source, findings, provider credentials and personal GitHub tokens out of
this exchange. Approve only trusted machines. A machine key authorizes requests
for repository-wide PR and check writes while its [approval](docs/machine.md#approve-a-machine) remains valid.
An SSH approval depends on the administrator retaining their role and signing key.
Disconnecting locally does not invalidate stolen copies.
Protect the watch directory as you would a private clone and a signing key. There is no
published v2 release/support matrix or bug bounty.
Do not infer a response-time SLA from these reporting instructions.

## Implemented controls

- Local Git/source capture uses bounded reads, confined root file access,
  explicit source-path/mode validation, and owned source copies.
- Capture records symlink text for identity without reading through the link.
  Both revisions of that path are withheld. Changed links force partial coverage.
  Symlinked parent directories, unsupported index entries, conflicts and
  over-limit input fail capture.
- Git children do not inherit credential-bearing environment or directory/index
  overrides. Hooks, filesystem monitors, filters, external diffs, text converters,
  lazy fetches and replacement objects are not used for capture.
- Reports must match the full captured identity and validated changed locations.
  Partial, failed and cancelled outcomes cannot be relabelled clean completion.
- Shared preparation (`engine`) filters both source revisions with exact operator
  overrides, strips withheld quotes, and prevents excluded-file coverage claims.
  Admitted source is held as captured in-memory copies; no workspace is written.
- The `diffuse` reviewer measures coverage from the lines returned by its tools.
  `report` requires an exact quote from an addition or removal returned in an earlier turn.
  Rechecks also require a previously inspected line on the current head.
  The provider client sends requests to the configured endpoint only, with
  redirects and proxies disabled and header-only provider credentials.
  The optional [Claude](docs/contributing/architecture.md#claude) provider runs the
  installed `claude` program instead, without its file access, tools, settings or saved
  sessions. Retries stay on the selected endpoint. Provider
  requests, responses, tools and time are bounded.
- Repository guidance (`.diffuse/AGENTS.md`) is read from the base revision only,
  bounded to 8 KiB of text, and cannot change disclosure, validation or exclusions.
  Repository policy can further restrict source. Linked checkouts require an
  explicit [operator grant](docs/guidance.md#linked-repositories). Their admitted
  source can reach the reviewer and verifier. A report can describe linked
  behavior, so grant access only when the publication audience is appropriate.
- Posted GitHub text has mentions, images, media and iframe tags and HTML comments
  neutralized; markers that suppress a repeat or locate the summary are trusted only on
  comments by the publisher's own bot login; and publication refuses a review of any
  commit other than the pull request head.

Trust the installed Git binary, and `claude` if you use the Claude provider. Diffuse runs with the operator’s filesystem privileges. See [how it works](docs/contributing/architecture.md) for the capture limits and validation contract.

## Current limitations and data handling

Captured source is confidential input. Tracked secrets are **not** automatically
removed. `review --dry-run` and saved reviews can quote changed lines and surrounding code.
Source copied for diffing can
remain in temporary storage after a forced kill or host failure. Private temp
permissions and normal cleanup do not provide encrypted storage or guaranteed
erasure. Review output before sharing it, and secure the host/temp volume.

Capture is not an atomic filesystem transaction. It detects some concurrent
changes, not every possible cross-file race. Source maps are mutable trusted Go
data, not a signed transport. Evidence/coverage checks do not prove a claimed
defect is real or that an agent understood every file.

The CLI has no remote review API, webhook listener, archive transport or
multi-user authorization. The [App guide](docs/contributing/github.md#optional-diffuse-github-app)
describes the separate integration service. No source is intentionally uploaded by `review --dry-run`. The
`review` command intentionally sends admitted source to the selected
model endpoint, and `review --publish` posts findings to a GitHub pull
request with the job's own token. Its heuristics can miss secrets, and provider retention policy
is not enforced by local validation. See [how it works](docs/contributing/architecture.md).
Saved reviews under `~/.diffuse/sessions` store repository and branch names,
PR links, scope, findings, evidence and limited patch context. Protect that
directory and its backups. `diffuse history` reads across checkouts within
this private home. Only `history --github OWNER/REPO` requests published
summaries from GitHub, using the operator's GitHub credentials. Remote
summaries are display-only and are never passed to a model.

## Deployment boundaries

Treat source, diffs, repository configuration, webhooks and model output as
untrusted. Do not execute repository-supplied code simply to inspect it.

- Use shared preparation's visible exclusions and scoped operator overrides
  before provider calls. Its heuristics are not complete secret detection;
  source destinations must remain operator-controlled. See
  [how it works](docs/contributing/architecture.md#what-is-withheld) for the implemented rules and limitations.
- Keep GitHub credentials out of the provider client. Give provider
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
