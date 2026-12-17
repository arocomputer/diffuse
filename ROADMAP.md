# Roadmap

Where Diffuse is going and in what order. Everything marked *not started* or *proposed*
does not exist yet. Each pull request that finishes an item updates its status here, so
this file is the one place that says what is built and what is next. For what exists
today, read [usage](docs/usage.md) and [how it works](docs/how-it-works.md).

## Next milestone — GitHub pull request review

The [review harness](docs/harness.md) uses **TypeScript on Bun and Go**.
The first milestone is a review on a real pull request. Follow a change into
an unchanged caller, post a summary and an inline finding when the change breaks
that caller, and stay quiet on the equivalent safe change. Rerunning the review
must not duplicate the comment.

Go owns the review loop. The OpenAI preset runs one Bun worker per review. Local reviews remain available while new work focuses
on pull requests. The [stack decision](docs/stack.md) explains the split.

## Current design

- **Review only.** `diffuse` reports findings. It never edits the reviewed repository.
- **Bring your own reviewer.** Three kinds, one config line:
  - `diffuse`, the built-in reviewer, using a model provider and your key. It has the
    review tools over the captured source (`read`, `search`, `report`, `finish`), plus a
    sandboxed `bash` on eligible Chat Completions and Messages hosts, and no network tool.
  - `claude` and `codex`, Diffuse's own pinned copies of those agents with their own
    sign-in, kept apart from any copy you installed yourself. They keep their native
    tools. Attaching Diffuse tools to both agents was an earlier proposal.
- **A loop with tools, not a pipeline.** The reviewer decides what to read next from
  what it just read, follows a call into another file, and checks history. Diffuse
  gives it tools and a short brief, and measures what it covered. Prose tuning is not
  how quality improves here: the brief stays short and stable, and the tools grow.
- **Reviewers propose, validation decides.** A finding is kept only if it anchors on a
  real added line and quotes it exactly. A reviewer's claim of coverage is not trusted
  once the tools can measure it; `finish` refuses a clean pass while a file is unread.
- **One bound, not a panel of knobs.** A review is limited by `timeout`. Internal budgets
  are generous enough that a thorough investigation never meets them.
- **Explicit routing.** The configured reviewer receives the admitted source.
  Branch names and commit messages cannot switch accounts.
- **Review on open by default.** The recommended workflow reviews a pull request when it
  opens or leaves draft; reviewing every push is opt-in. A re-run never repeats a
  finding already on the pull request.
- **The CLI never phones home**, never falls back silently to another provider, and
  works with no Diffuse service at all.
- **One minimal hosted piece: the Diffuse GitHub App** at `api.aro.computer/diffuse`
  (webhooks, setup, token exchange). It never receives source code, findings, model
  keys, agent sign-ins or SCM tokens other than the short-lived, repository-scoped
  installation token it mints.
- **One report, three renderers**: terminal, GitHub, JSON. They show the same facts.
- **Severity is a judgment the reviewer reports**, shown as **P0** critical, must fix;
  **P1** high, should fix; **P2** medium, consider fixing. Every finding is shown; the
  saved review keeps every finding.
- **Where things live.** One Cloudflare Worker, `aro` (repository `arocomputer/site`), in
  the `Aro Computer Company` account. It serves `aro.computer` and its subdomains: the
  product page is `https://aro.computer/diffuse`, and Aro's API, including the Diffuse
  hub under `/diffuse`, is `https://api.aro.computer`. It deploys only through that
  repository's GitHub Actions after a merged pull request, and keeps its name.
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
request, JSON); the `diffuse` reviewer, a bounded model loop over Chat Completions, OpenAI Responses and
Anthropic Messages with providers as data, working through the review tools `read`,
`search`, `report` and `finish` (and a sandboxed `bash`) with coverage measured from
reads or declared by `finish`; one brief shared by all three reviewers, the diff in the
first message, and repository rules from `.diffuse/rules.md` on the base revision; an
optional `--verify` second pass; no repeats of earlier findings on a pushed pull
request; sandboxed
Claude Code and Codex on Linux (bubblewrap, on an allowlist of mounts proven by sentinel
tests); one flat config written by `diffuse setup` with an arrow-key list; `doctor`,
`update`, `uninstall`, `paths`, completions; local review history with the reviewer's
own output kept beside each record; publishing a review and a check to a pull request
from CI; a release workflow and self-update (no release published yet); `./x evals`
over 35 labelled cases, with the original 33 run live with both agents; an import-rule check
that keeps [src/README.md](src/README.md) true. The packages are `engine` (with
`engine/report` and `engine/capture`), `agents` (with `agents/share`, its `sandbox` and
`tools`, `agents/claude`, `agents/codex` and `agents/diffuse`), `store` (`home`,
`config`, `reviews`), `publish/github` and `cli` (`term`, `review`, `manage`,
`complete`).

## Earlier milestones and proposals

The PR harness takes priority. Unfinished items below are retained for context.

### 1. Fewer knobs — built

`--working` includes new files, so `--include-untracked` is gone. The three request,
tool-call and token budgets left the config; `timeout` is the one bound. The
repository's file is `.diffuse/rules.md` and the shared brief is `brief.md`. The
recommended workflow reviews on open and on leaving draft.

### 2. One reviewer per configuration — built

The OpenAI preset runs streamed Responses on Bun with the four Go review tools.
A scripted review exercises a read and a finish. A truncated finish stays partial.
Live review quality and delivery still need verification.

### 3. The review tools for the agents — not started

A hidden `diffuse` subcommand that speaks stdio MCP to Claude Code and Codex and attaches
three tools: `report` and `finish`, as the `diffuse` reviewer has them, and `history`,
read-only Git log and blame for a path at the base revision, the one investigative tool
every reviewer reaches for and none of ours has today. The agents keep their native
reading and searching. The event stream goes to a file, so a timeout keeps what was
already reported, and the free-text JSON report path is deleted with its parser (the
only miss in the first live runs was a malformed JSON object). Agents are trimmed: our
brief as the system prompt, unneeded features off.

*Done when:* all three reviewers report through `report` and `finish`, coverage in every
report is measured, not claimed, and `history` shows up in the saved log of a review
that needed it.

### 4. Measurement that can be trusted — first runs done

Done once: Claude Code and Codex over the original 33 cases, one attempt each. Neither reported
anything on the ten clean and trap cases; each found every labelled defect but one, and
the extra findings they agreed on were real second defects in three cases, since fixed.

Next: cases that are not one file. Six to eight where the defect is visible only from a
caller, a sibling pattern or an interface elsewhere; one change of thirty to forty files
with three defects; two where the only correct finding exists because `.diffuse/rules.md`
says so. Then three runs per case, averaged, with labels carrying severity so only P0
and P1 count, and the `diffuse` reviewer measured with a provider key. A change to the
brief or the tools ships only if precision does not drop and recall rises. Sharding for
large pull requests, if the large case shows files skipped.

### 5. The verification pass — decide with data

`--verify` re-investigates the findings in a fresh context. It is unmeasured and about
doubles the cost. Item 4's repeated runs decide it: if it does not remove noise without
dropping real findings, the flag, the config field, `engine/verify.go` and the
verification brief are deleted.

### 6. Rules — file renamed, scope later

`.diffuse/rules.md` is read from the base revision as advice, never as configuration.
Later, if a repository needs it: rules per directory (`.diffuse/rules/`), each with a
scope, read the same way. Not started.

### 7. The hosted GitHub App — endpoints live, App not registered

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
- The addressed rate: of the findings posted on merged pull requests, how many were
  followed by a change to that line before merge. It is the one quality number that
  needs no labels, and the App can compute it from the merge diff.
- Thread replies that answer questions or take pushback, and `@diffuse review`
  (proposed) to run again.
- The hub stores only the installation-to-account mapping, a repository allowlist and
  recent delivery IDs. Secrets live in the host's secret store, never in this repository.

*Done when:* installing the App on a test repository produces a review under the App's
identity with no hand-made token, and a replayed delivery does nothing twice.

### 8. Release — built, nothing published yet

The release workflow (signed binaries with checksums and an SBOM, a draft release) and
`diffuse update` exist ([releasing](docs/development.md#releasing)). No tag has been
pushed: the cosign pins and the artifact policy must be agreed first. Until then a
server runs `go install .` from a checkout of `main`; `~/.diffuse` and the agents'
sign-ins are untouched by reinstalling.

## Later, not scheduled

- Learning from reactions and replies on the pull request: a finding that resembles
  several the team marked unwanted is held back. It needs the App's storage per
  organization, and it must never hold back a security or correctness finding.
- Running the repository's own tests inside the sandbox when the reviewer asks, with the
  output kept as evidence beside the finding.
- A cheap first pass that names the files worth reading, so the model reads fewer.
- A network allowlist limited to the reviewer's provider, with a live check per pinned
  agent ([agents](docs/agents.md#not-built-yet-provider-only-network-access)).
- A local web interface for browsing saved reviews.
- Organization and user accounts and settings on the hosted App.
- A zero-workflow mode in which the App starts the review without a workflow file.
- Sandboxing on macOS and Windows.
- Diagrams in the pull request summary.
- An MCP server that other tools call to start a review, only if an editor integration
  needs it. Agents can already run `diffuse review --format json`.

## Not planned

- Running reviews on hosted infrastructure on behalf of others. That would put source
  code and model keys in our custody.
- Suggested fixes, applied or pasted. Diffuse reports; the author decides.

## Open questions

- **Who runs the review under the App:** the user's own CI job first. A runner that polls
  the hub is the alternative.
- **Registering the App:** an owner of the `arocomputer` organization has to create it,
  choose a webhook secret, set the same value on the Worker with
  `npx wrangler secret put DIFFUSE_WEBHOOK_SECRET`, and use these URLs: webhook
  `https://api.aro.computer/diffuse/github/webhook`, setup
  `https://api.aro.computer/diffuse/github/setup`, callback
  `https://api.aro.computer/diffuse/github/callback`.
