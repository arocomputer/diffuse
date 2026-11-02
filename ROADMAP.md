# Roadmap

Where Diffuse is going and in what order. Everything marked *not started* or *proposed*
does not exist yet. Each pull request that finishes an item updates its status here, so
this file is the one place that says what is built and what is next. For what exists
today, read [usage](docs/usage.md) and [how it works](docs/how-it-works.md).

Diffuse reviews: it reads a pull request, or your local changes, as a whole and reports
the real bugs in it.

## Decisions already made

- **Review only.** `diffuse` reports findings.
- **Bring your own reviewer.** Three kinds, one config line:
  - `diffuse`, the built-in reviewer, using a model provider and your key. It has the
    review tools over the captured source (`read`, `search`, `report`, `finish`), plus a
    sandboxed `bash` where the sandbox works, and no network tool. The effect of `bash`
    on quality is still to be measured.
  - `claude` and `codex`, Diffuse's own pinned copies of those agents with their own
    sign-in, kept apart from any copy you installed yourself. They keep their native
    tools; only `report` and `finish` are attached to them (decided; to be measured).
- **The CLI never phones home**, never falls back silently to another provider, and
  works with no Diffuse service at all.
- **One minimal hosted piece: the Diffuse GitHub App** at `api.aro.computer/diffuse`
  (webhooks, setup, token exchange). It never receives source code, findings, model
  keys, agent sign-ins or SCM tokens other than the short-lived, repository-scoped
  installation token it mints.
- **Reviewers propose, validation decides.** A finding is kept only if it anchors on a
  real added line and quotes it exactly. A reviewer's claim of coverage is not trusted
  once the tools can measure it.
- **One report, three renderers**: terminal, GitHub, JSON. They show the same facts.
- **Severity is a judgment the reviewer reports; what to show is policy** applied
  afterward, so the saved review always keeps every finding. Findings carry a priority
  badge: **P0** critical, must fix; **P1** high, should fix; **P2** medium, consider
  fixing.
- **Where things live.** One Cloudflare Worker, `aro` (repository `arocomputer/site`), in the
  `Aro Computer Company` account. It serves `aro.computer` and its subdomains: the product
  page is `https://aro.computer/diffuse`, and Aro's API, including the Diffuse hub under
  `/diffuse`, is `https://api.aro.computer`. It deploys only through that repository's
  GitHub Actions after a merged pull request, and keeps its name.
  - The hub console, where installations, repositories and later organization and user
    settings are managed, will be `https://diffuse.aro.computer`. Until it exists that
    host keeps redirecting to the product page.
- **Output does not repeat the tool's name.** The GitHub bot and the command are already
  named `diffuse`, so comments, summaries and the terminal header say nothing about it.
  Where the CLI must name itself, such as a command to run, it prints lowercase `diffuse`,
  as `claude` and `codex` do. Prose and documentation keep "Diffuse".

## Built

Capture of committed or uncommitted changes with sensitive and binary files withheld; a
pinned change identity; validated reports with optional severity, summary and a
per-finding fingerprint; one view of a result rendered three ways (terminal, pull
request, JSON); the `diffuse` reviewer, a bounded model loop over Chat Completions and
Anthropic Messages with providers as data, working through the review tools `read`,
`search`, `report` and `finish` (and a sandboxed `bash`) with coverage measured from
reads or declared by `finish`; one set of instructions shared by all three reviewers, the
diff in the first message, and repository guidance from `.diffuse/review.md` on the base
revision; an optional `--verify` second pass; no repeats of earlier findings on a pushed
pull request; an advisory when author and reviewer are the same model family; sandboxed Claude Code
and Codex on Linux (bubblewrap, on an allowlist of mounts proven by sentinel tests);
one flat config written by `diffuse setup` with an arrow-key list; `doctor`, `update`,
`uninstall`, `paths`, completions; local review history; publishing a review and a
check to a pull request from CI; a release workflow and self-update (no release
published yet); an evaluation tool and a small corpus; an import-rule check that keeps
[src/README.md](src/README.md) true. The packages are `engine` (with `engine/report`
and `engine/capture`), `agents` (with `agents/share`, its `sandbox` and `tools`,
`agents/claude`, `agents/codex` and `agents/diffuse`), `store` (`home`, `config`,
`reviews`), `publish/github` and `cli` (`term`, `review`, `manage`, `complete`).

## Next, in order

### 1. Report model and renderers — built

Optional `severity` (P0, P1, P2), `summary`, a per-finding fingerprint and measured
coverage are in the report. The terminal renderer puts the verdict first, sorts
findings by severity, wraps text behind a line-number gutter and prints `[P1]` labels
without color; the GitHub renderers edit one summary comment in place with no product
name in it, post inline comments with a severity label and a hidden fingerprint so a
re-run never repeats an open finding, and post a check with a one-line title.
Golden-file tests cover all three on saved reviews, including one without severity.

### 2. The `diffuse` reviewer kind — built

`kind = "diffuse"` plus a provider replaced the `api` and `anthropic` kinds; an old
config says to run `diffuse setup`. Setup asks which reviewer, then which provider.
Every name the CLI prints is lowercase `diffuse`, as `claude` and `codex` are.

### 3. Sandbox hardening — built, network allowlist later

The agent sandbox exposes an allowlist of mounts instead of a read-only root, with a
minimal PATH, and sentinel tests prove that a secret outside the allowlist cannot be
read and that the agent cannot replace its own executable through its home. Network
stays shared; a network allowlist limited to the reviewer's provider, with a live check
per pinned agent because vendors change their hostnames, is a separate later step
([agents](docs/agents.md#not-built-yet-provider-only-network-access)).

### 4. The review tools — tools and the `diffuse` reviewer built, agents next

Built: the four tools `read`, `search`, `report` and `finish` in `agents/share/tools`,
transport-agnostic; a short `instructions.md` about judgment only, with the
output contract in the tool descriptions and schemas; `report` validates the anchor and
the quote at once and answers with the true line text on a mismatch; `finish` refuses
to finish while a refused report is unresolved and a refusal withdraws a finish
accepted in the same response; a run that never finishes is `partial`, never a clean
pass; coverage is computed from what was actually read. The `diffuse` reviewer uses
them as provider function tools.

Next: a hidden `diffuse` subcommand that speaks stdio MCP to the agents and attaches
`report` and `finish` to them, while they keep their native tools for reading and
searching; the event stream the session already writes then goes to a file, so a
timeout keeps what was already reported. Agents are trimmed: our own system prompt,
unneeded features off, built-in shell off. Measured on Codex, this removes about half
of its fixed token overhead. The `diffuse` reviewer already has a sandboxed `bash`
tool; its effect on quality is to be measured.

*Done when:* all three reviewers report through `report` and `finish`, the agents'
free-text JSON path is deleted, and coverage in every report is measured, not claimed.

### 5. Review quality — corpus and verify pass built, first live runs done

Built: `./x evals` and a corpus of 33 labelled cases, including removed-check, trap,
injection and clean cases; a `--verify` second pass in a fresh context over the reported
findings (unconfirmed ones stay in the saved review).

Done once: Claude Code and Codex over all 33 cases, one attempt each. Neither reported
anything on the ten clean and trap cases; each found every labelled defect but one
(Claude Code returned one malformed report), and the extra findings they agreed on
turned out to be real second defects in three cases, which were fixed.

Not started: repeated runs for variance; the `diffuse` reviewer, which needs a provider
key; an old-versus-new instruction comparison, three runs each, where a change ships
only if precision does not drop and recall rises; measuring whether the verify pass
and `bash` help; and sharding for large pull requests so every file is examined.

*Done when:* the shipped instructions beat the previous ones on the corpus.

### 6. The hosted GitHub App — endpoints live, App not registered

- Register the App with minimal permissions (pull requests write, checks write,
  contents read) and events (`pull_request`, `pull_request_review_comment`,
  `issue_comment`, `installation`, `installation_repositories`).
- The hub routes under `https://api.aro.computer/diffuse` are live in the `aro` Worker:
  `GET /health`; `POST /github/webhook`, which checks the signature on the raw body and
  answers 503 until `DIFFUSE_WEBHOOK_SECRET` is set; and `GET /github/setup` and
  `GET /github/callback`, which redirect to `diffuse.aro.computer` and drop their query.
  Still to build: deduplication on the delivery ID (it needs a storage binding),
  processing of events, and the token exchange below.
- The console at `diffuse.aro.computer`: sign in with GitHub, see installations and
  repositories, and later organization and user settings. Not started.
- Token exchange: a workflow proves its identity with its GitHub OIDC token and receives
  a short-lived, repository-scoped installation token, so comments come from the App.
  The exact exchange format is still to be confirmed.
- Thread replies that answer questions or take pushback, and `@diffuse review`
  (proposed) to run again.
- The hub stores only the installation-to-account mapping, a repository allowlist and
  recent delivery IDs. Secrets live in the host's secret store, never in this repository.

*Done when:* installing the App on a test repository produces a review under the App's
identity with no hand-made token, and a replayed delivery does nothing twice.

### 7. Release — built, nothing published yet

The release workflow (signed binaries with checksums and an SBOM, a draft release) and
`diffuse update` exist ([releasing](docs/development.md#releasing)). No tag has been
pushed: the cosign pins and the artifact policy must be agreed first.

## Later, not scheduled

- A local web interface for browsing saved reviews.
- Organization and user accounts and settings on the hosted App.
- A zero-workflow mode in which the App starts the review without a workflow file.
- Sandboxing on macOS and Windows.
- Diagrams in the pull request summary.
- Learning from reactions and replies, which needs hosted storage per organization.
- An MCP server that other tools call to start a review, only if an editor integration
  needs it. Agents can already run `diffuse review --format json`.

## Not planned

- Running reviews on hosted infrastructure on behalf of others. That would put source
  code and model keys in our custody.

## Open questions

- **Who runs the review under the App:** the user's own CI job first. A runner that polls
  the hub is the alternative.
- **Registering the App:** an owner of the `arocomputer` organization has to create it,
  choose a webhook secret, set the same value on the Worker with
  `npx wrangler secret put DIFFUSE_WEBHOOK_SECRET`, and use these URLs: webhook
  `https://api.aro.computer/diffuse/github/webhook`, setup
  `https://api.aro.computer/diffuse/github/setup`, callback
  `https://api.aro.computer/diffuse/github/callback`.
