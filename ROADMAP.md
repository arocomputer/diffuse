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
  - `diffuse`, the built-in reviewer, using a model provider and your key. It has only
    read and search tools over the captured source: no shell, no network tool.
  - `claude` and `codex`, Diffuse's own pinned copies of those agents with their own
    sign-in, kept apart from any copy you installed yourself.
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
- **Where things live.** Two Cloudflare Workers, in the `Aro Computer Company` account:
  - `aro` (repository `arocomputer/site`) serves `aro.computer` and its subdomains. The
    product page is `https://aro.computer/diffuse`, and the site's own API is
    `https://aro.computer/api`. It deploys only through that repository's GitHub Actions
    after a merged pull request. It must keep its name and keep serving
    `/api/unsubscribe`.
  - `api` (private repository `arocomputer/api`) serves `https://api.aro.computer`: the
    API identity, the Diffuse hub under `/diffuse`, and `/unsubscribe`, which it forwards
    to `aro` through a service binding so links in emails already sent keep working. It is
    deployed by hand with `wrangler deploy` until the owner stores a Cloudflare API token
    as a repository secret. Only this Worker declares `api.aro.computer`; if `aro` ever
    declared it, a deploy would take the hostname back.
  - The hub console, where installations, repositories and later organization and user
    settings are managed, will be `https://diffuse.aro.computer`. Until it exists that
    host keeps redirecting to the product page.
- **Output does not repeat the tool's name.** The GitHub bot and the command are already
  named `diffuse`, so comments, summaries and the terminal header say nothing about it.
  Where the CLI must name itself, such as a command to run, it prints lowercase `diffuse`,
  as `claude` and `codex` do. Prose and documentation keep "Diffuse".

## Built

Capture of committed or uncommitted changes with sensitive files withheld; a pinned
change identity; validated reports; the built-in model loop over Chat Completions and
Anthropic Messages with providers as data; sandboxed Claude Code and Codex on Linux
(bubblewrap); one flat config written by `diffuse setup` with an arrow-key list; `doctor`,
`update`, `uninstall`, `paths`, completions; local review history; publishing a review
and a check to a pull request from CI; an evaluation tool and a small corpus; a layering
check that keeps [src/README.md](src/README.md) true.

## Next, in order

### 1. Report model and renderers — not started

Add optional `severity` (P0, P1, P2), `summary`, a per-finding fingerprint and
verified coverage to the report. Build:

- the terminal renderer: verdict first, findings sorted by severity, wrapped text, a
  line-number gutter, `[P1]` labels without color, no header that repeats the command,
  and a live progress line;
- the GitHub renderers: one summary comment edited in place, with no product name in its
  text; inline comments with a severity label and a hidden fingerprint, so a re-run never
  repeats an open finding; and a check with a one-line title.

*Done when:* golden-file tests pass for all three renderers on saved reviews, a re-run
posts no duplicate comments, and a review with no severity still renders cleanly.

### 2. The `diffuse` reviewer kind — not started

Replace the `api` and `anthropic` kinds with `kind = "diffuse"` plus a provider. Setup
asks which reviewer, then which provider. Every name the CLI prints is lowercase
`diffuse`, as `claude` and `codex` are. Documentation keeps "Diffuse".

*Done when:* an old config says to run `diffuse setup`, and the CLI's output contains no
capitalized product name.

### 3. Sandbox hardening — not started

Today the agent sandbox shares the network, can read most of the filesystem, and
re-exposes PATH directories that live in your home.

- Filesystem allowlist instead of a read-only root, and a minimal PATH.
- A sentinel test that proves a secret outside the allowlist cannot be read.
- Then, as a separate step, a network allowlist limited to the reviewer's provider, with
  a live check per pinned agent because vendors change their hostnames.

*Done when:* the sentinel test passes on both pinned agents and the network allowlist
has a live check.

### 4. The review tool server — not started

A hidden `diffuse` subcommand speaks stdio MCP to the agents and exposes `read`,
`search`, `report_finding` and `finish_review`. The `diffuse` reviewer gets the same
functions as native tools.

- A short `diffuse-instructions.md` about judgment only; the output contract lives in
  the tool descriptions and schemas, so local and pull request reviews share it.
- `report_finding` validates the anchor and the quote at once and answers with the true
  line text on a mismatch; `finish_review` refuses to finish while a rejected report is
  unresolved; a run that never finishes is `partial`, never a clean pass.
- Findings stream to a file, so a timeout keeps what was already reported.
- Coverage is computed from what was actually read.
- Agents are trimmed: our own system prompt, unneeded features off, built-in shell off.
  Measured on Codex, this removes about half of its fixed token overhead.

*Done when:* all three reviewers report through the same tools, the free-text JSON path
is deleted, and coverage in the report is measured, not claimed.

### 5. Review quality — not started

- About 25 evaluation cases from real defects, including removed-check and clean cases.
- An old-versus-new instruction comparison, three runs each. A change ships only if
  precision does not drop and recall rises.
- A fresh-context verify pass per finding, and sharding for large pull requests so every
  file is examined.

*Done when:* `./x evals` reports precision and recall over the corpus and the shipped
instructions beat the previous ones on it.

### 6. The hosted GitHub App — endpoints live, App not registered

- Register the App with minimal permissions (pull requests write, checks write,
  contents read) and events (`pull_request`, `pull_request_review_comment`,
  `issue_comment`, `installation`, `installation_repositories`).
- The hub routes under `https://api.aro.computer/diffuse` are live in the `api` Worker:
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

### 7. Release — not started

A first tagged release, signed binaries with checksums, and a way for `diffuse` to
update itself. Nothing has been released yet.

## Later, not scheduled

- A local web interface for browsing saved reviews.
- Organization and user accounts and settings on the hosted App.
- A zero-workflow mode in which the App starts the review without a workflow file.
- Sandboxing on macOS and Windows.
- Repository-level review guidance, read as advice and never as configuration.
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
- **Automatic deploys of the `api` Worker:** they need a Cloudflare API token stored as a
  secret of `arocomputer/api`, which only the owner can create.
