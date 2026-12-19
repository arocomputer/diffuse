# Usage

```text
diffuse setup        configure reviews and optional GitHub automation
diffuse settings     switch models, manage provider keys and set a review timeout
diffuse login        sign in and select a hosted provider
diffuse logout       sign out of a named provider or the current one
diffuse review       review your changes
diffuse history      browse saved local and GitHub reviews
diffuse review show  reopen the latest result for HEAD
diffuse recheck      check earlier findings against the current branch
diffuse feedback     accept, dismiss or clear feedback on a finding
diffuse connect github OWNER/REPO     register a repository for automatic review
diffuse disconnect github OWNER/REPO  stop monitoring a repository locally
diffuse up           enable automatic startup, or pass --foreground or --once
diffuse status       show automatic reviews. Add --watch for live updates
diffuse logs         show recent watcher activity
diffuse down         stop reviews and disable automatic startup
diffuse doctor       check locally. Add --online to test provider and GitHub access
diffuse update       update Diffuse. --check only reports Diffuse versions
diffuse uninstall    remove reviews, keys, cache and config with --all. --dry-run shows it first
diffuse paths        show where Diffuse keeps things, and how big they are
diffuse completions  bash | zsh | fish
diffuse version
```

For [automatic reviews](github.md#review-on-your-machine), use interactive `diffuse setup`.
Passing provider flags keeps setup local and noninteractive.

Interactive commands show progress after a short delay. During review,
`Analyzing changes` and elapsed time stay above the last three inspections.
When the model returns public text, the latest update appears in up to three
lines. Some models only call tools. These updates are temporary and may
quote source code. The final report appears below the selected model, elapsed
time and recent inspections in terminal scrollback. The temporary paragraph
disappears. Use `--verbose` for the full inspection list and usage details.
Animated updates and reviews hide the cursor between steps and restore it
when the command finishes or you press Ctrl-C.
Set `NO_COLOR=1` to disable color and animation. Piped output, CI, JSON and
Markdown skip progress animation.

Run `diffuse login` for a provider menu or pass the provider directly.
Use [diffuse login chatgpt](configuration.md#chatgpt-subscription) for plan access,
including from an SSH session.
Use [diffuse login anthropic](configuration.md#save-a-provider-key) or `diffuse login openai`
for a hidden API key prompt. [diffuse login opencode](configuration.md#opencode)
asks you to choose Zen or Go. To skip that question, use `diffuse login opencode-zen`
or `diffuse login opencode-go`.

`diffuse logout` signs out of the active provider.
Pass a provider name to sign out of a different one without changing the active model.

On a terminal the first review offers setup. Choose a provider and supply a
model if it lacks a default. For scripts use `diffuse setup --provider <id>`
with optional `--model M`. A custom provider needs both `--model M` and
`--endpoint URL`. Run `diffuse doctor` to check the setup without calling a
model. Use `diffuse login --list` to see saved accounts.

Use [diffuse settings](configuration.md#reviewer-settings) to change your default
without replacing your favorites or timeout. Use `diffuse settings --refresh`
to fetch model metadata. For a local key check without contacting a provider,
run `diffuse doctor`.

## Diagnostics

`diffuse status` reads [automatic review activity](github.md#review-on-your-machine)
on this machine. It never contacts GitHub or starts a review.
Use `diffuse status --watch` to refresh in place once a second. Ctrl-C closes
the display and leaves the service alone. Without animation it prints once.

`diffuse doctor` checks credentials for each configured reviewer, Git and Bun,
storage access and the local service for connected repositories. An intentionally
stopped service is fine. Use `--format json` for scripts.

`diffuse doctor --online` also checks the default provider key where supported
and contacts GitHub and the App for each connected repository. It checks the
repository identity, requests a short-lived bot token and immediately revokes it.
It calls no model, fetches no source and publishes nothing. Use
`diffuse doctor --online PROVIDER` for a provider-only check.

## Install

**Nothing has been released yet. These install methods work once the first release is
published.** Until then, follow the [quick start](../README.md#quick-start) in a trusted checkout.

With Homebrew, on macOS or Linux:

```sh
brew install arocomputer/tap/diffuse
```

Or download a published `v0.MINOR.PATCH` archive for `linux` or `darwin`, on `amd64` or
`arm64`, and verify it before installing. For example, for `v0.1.0` on macOS arm64:

```sh
(
set -e
version=v0.1.0
archive="diffuse_${version}_darwin_arm64.tar.gz"
gh release download "$version" --repo arocomputer/diffuse -p "$archive" -p SHA256SUMS
gh attestation verify "$archive" --repo arocomputer/diffuse \
  --signer-workflow arocomputer/diffuse/.github/workflows/release.yml \
  --source-ref "refs/tags/$version"
grep -F "  $archive" SHA256SUMS | shasum -a 256 -c -
tar -xzf "$archive"
mkdir -p "$HOME/.local/bin"
install -m 755 "${archive%.tar.gz}/diffuse" "$HOME/.local/bin/diffuse"
)
```

[Releasing](development.md#releasing) says what
each check proves. Each archive also carries `LICENSE`, `NOTICE` and `TRADEMARKS.md`;
preserve them when redistributing.

Alternatively, with the Go version in `go.mod`:

```sh
mkdir -p "$HOME/.local/bin"
GOBIN="$HOME/.local/bin" go install github.com/arocomputer/diffuse@v0.1.0
```

Put `$HOME/.local/bin` on `PATH` for either download. Reviews need Git and Bun on `PATH`.

## update

`diffuse update` explicitly checks the latest published release of
`arocomputer/diffuse` on GitHub. There is no background update check.
In a terminal, a vertical line connects the version change and result.
A spinner marks the active step.
`DIFFUSE_RELEASE_URL` overrides the API base URL (default `https://api.github.com`);
offline tests use a literal loopback HTTP server.

`diffuse update --check` reports the current version, latest version and whether an update
is available, and exits `0` either way. It changes nothing.
Before the first release, a GitHub `404` is reported as no published release.

Only canonical `v0.MINOR.PATCH` versions are compared, numerically. The updater never
downgrades. A development or unsupported build gets an explicit manual-install message;
an unstamped source build or `go install` build is never replaced automatically.
`diffuse version` continues to show a release stamp, a recorded Go module version, or `dev`.

For an eligible archive installation, the updater downloads this platform's archive and
`SHA256SUMS` from the same release, checks SHA-256, extracts only the regular binary into a
temporary file beside the executable with the old binary's permission bits (keeping it
executable), syncs it, renames it atomically over the old binary, then syncs the directory.
Downloads require HTTPS (literal loopback HTTP is accepted for tests), redirects require
HTTPS, metadata and checksum manifests are limited to 1 MiB each, and archives and binaries
to 128 MiB each. A checksum mismatch fails and leaves the old binary untouched.

The CLI does **not** verify the release's attestation. Checksums detect corruption;
manual [attestation verification](development.md#releasing) authenticates the archive to
the release workflow. An install run through a symlink (the binary or any parent
directory, as found from the command you ran and `PATH`), a path that does not match the
running executable, known system/package-manager directories, Go installations and
unwritable directories get a manual update notice and exit `0`. In a terminal,
the notice links to the release. Piped output includes the installation commands.
Use the original package manager for its installations; no privilege escalation is attempted.

## Housekeeping

`diffuse paths` lists the config, saved credentials and review history under `~/.diffuse`
(or `DIFFUSE_HOME`) with their sizes. Preview deletion with
`diffuse uninstall --dry-run`. Use `diffuse uninstall --all` to delete the
config, saved credentials, saved reviews and [watcher data](github.md#review-on-your-machine).
Stop the watcher and revoke machine approvals first. Run `diffuse logout chatgpt` first to request revocation. The command asks for confirmation unless you pass
`--yes`. It leaves the program and any other files in the directory alone.

`diffuse completions zsh` (or `bash`, `fish`) prints a completion script: for example
`source <(diffuse completions bash)`, or `diffuse completions fish > ~/.config/fish/completions/diffuse.fish`.

## review

```sh
diffuse review                       # committed work on this branch since the merge-base
diffuse review --base origin/main    # against a specific revision
diffuse review --working             # uncommitted changes against HEAD, new files included
diffuse review --instructions "focus on error handling"
diffuse review --dry-run             # show what would be sent, call nothing
```

| Flag | Meaning |
| --- | --- |
| `--base REV` | Compare against this revision. Default: the repository's default branch, found from local Git metadata (a single remote HEAD); if that is ambiguous you must pass one. Nothing is fetched. |
| `--working` | Review uncommitted work, staged, unstaged and new non-ignored files, against an exact base (default `HEAD`) instead of committed branch work. |
| `--instructions TEXT` | Extra guidance for this run, at most 4000 bytes. Trusted (it is yours, not the repository's), echoed on stderr, and it cannot override the output format or the withheld files. |
| `--site http://127.0.0.1:PORT` | Allow recorded UI reproduction on an isolated [local test site](browser.md). |
| `--video-url URL` | Link cited recordings under an operator-hosted HTTPS directory. Requires `--site`. |
| `--level default\|medium\|deep\|auto` | Pin a [review model](configuration.md#review-models) or choose by risk and change size. |
| `--author-lab LAB` | Supply a trusted author lab for [cross-lab review](configuration.md#cross-lab-review). Compatible with automatic or unspecified levels. |
| `--verify` | Reassess new findings with the configured verifier or the current reviewer. |
| `--recheck ID` | Check a saved review against current code. Local only. |
| `--no-local` | Skip personal rules and feedback. Incompatible with `--recheck`. |
| `--format text\|markdown\|json` | Markdown includes the change title, description, findings and expandable coverage. Dry runs support text and JSON only. JSON includes the validated report, reviewer digest, statistics, changed files and exclusions, plus `review_id` when the result was saved to history. |
| `--verbose` | Show all inspections, request counts and available token totals in text. On a dry run, include the selection reason. |
| `--publish` | Post the result to the GitHub pull request this CI job runs for ([github](github.md)). Incompatible with `--working`. |
| `--dry-run` | Preview the scope, prior finding count, guidance and model destinations. No model call or saved review. A plain preview works without a configured reviewer. |
| `--allow-path P` / `--exclude-path P` | Send one exact withheld file anyway / withhold one exact file. Repeatable. Allowing a sensitive file can disclose credentials. Symlinks and changed binary files stay withheld. |

A review sends admitted source to the endpoint you set up. Withheld files
(see [how it works](how-it-works.md#what-is-withheld)) are shown on stderr before the
request, as is `Guidance: .diffuse/AGENTS.md` when the repository has one.

The [provider worker](configuration.md#provider-protocols) needs Bun and a
streaming endpoint. Branch names and commit messages cannot select a provider.

### Repository guidance

Commit `.diffuse/AGENTS.md` for instructions specific to review. Describe
contracts and failure modes worth investigating. The system prompt stays
with Diffuse. A general `AGENTS.md` at the checkout root stays private.

Review instructions, policy and file references come from the base revision
(the merge base for committed changes, normally `HEAD` for working changes).
A pull request cannot change its own instructions. Directory instructions
such as `api/.diffuse/AGENTS.md` apply to admitted changes under that tree.
The root has priority, followed by directories in path order, up to 8 KiB
including directory names. Existing `.diffuse/rules.md` is a fallback at
each scope. Diffuse leaves the checkout untouched.

Use `diffuse review --working --dry-run` to see active instruction sources
and references. Commit changes to the base before trying them on a patch.

```markdown
# Reviewing this repository

This service handles payments. Check amounts, currencies and rounding against
the invoice total. Handlers under `api/` must never log a request body. Check
that each goroutine stops when its request context is cancelled.
Generated files under `gen/` are not reviewed; the generator is.
```

### Context files

All repository settings are optional. A [repository policy](repository.schema.json)
in `.diffuse/config.json` can add exclusions or request related repositories.
Model choices, credentials and execution settings stay in your private config.

```json
{
  "exclude": ["generated/**"],
  "context": { "repositories": ["team/client"] }
}
```

Use [`.diffuse/files.json`](files.schema.json) to point reviewers at existing
documents or schemas. Paths and scopes are relative to the repository root.
Both `exclude` and `scope` match whole paths. Use `?` for one character,
`*` for any sequence within a segment and `**` as a whole segment to span
directories. Omit `scope` to consider a reference on every review. Each
repository JSON file is limited to 64 KiB. Use up to 64 references and up to
64 patterns per list, each at most 256 bytes long. The initial hints have
a shared byte limit. The reviewer reads the actual text on demand through
the same disclosure filters as other source.

```json
{
  "files": [
    {
      "path": "docs/search.md",
      "description": "Response shape for an empty search",
      "scope": ["src/search/**"]
    }
  ]
}
```

### Linked repositories

Grant access in your **personal** `~/.diffuse/config.json`. The key must
match the repository request. Give the absolute path of a local checkout,
the permitted source checkouts or GitHub PR repositories, and every
provider/model that may inspect it, including a separate verifier.

```json
{
  "model": "chatgpt/gpt-6.1-terra",
  "context": {
    "repositories": {
      "team/client": {
        "path": "/work/client",
        "sources": ["/work/api", "team/api"],
        "destinations": ["chatgpt/gpt-6.1-terra"]
      }
    }
  }
}
```

Use canonical absolute paths. For a published review, granting the source
`team/api` means the PR audience can see findings informed by client code.
Authorize only repositories that may share this information. Remove the
grant to stop future captures. Existing reports and already captured reviews
retain their data.

Diffuse reads committed HEAD locally, applies the linked tree's disclosure
policy, and exposes admitted files under `@linked/team/client/` for inspection.
It never follows links recursively. Findings still need a changed primary
line. Requested links share the capture limits, with at most eight links.
A missing or unauthorized link leaves the review partial. Check revisions
and availability with `review --dry-run --format json`.

### Personal rules and feedback

Local reviews also read `~/.diffuse/AGENTS.md` or `$DIFFUSE_HOME/AGENTS.md` if it
exists. Use up to 8 KiB of UTF-8. Invalid text, symlinks, special files and
recognized credential markers fail preparation. Do not include secrets. The
model receives the rules as text. Explicit instructions for this review take
priority over personal preferences, then repository guidance. Preview them
with `diffuse review --working --dry-run --format json`. Omit personal inputs
with `--no-local`. Publication omits them automatically.

Run `diffuse feedback` to choose a local review and finding, or press `f`
on a finding's review in `diffuse history`. You can accept, dismiss or clear
a decision. A reason is required for accepting or dismissing a finding.

For scripts use the finding's position
in the terminal review, starting at 1 in severity order. Replace `REVIEW_ID`
with the saved ID or a unique prefix of at least four characters.

```sh
diffuse review feedback REVIEW_ID 1 dismiss "The dispatcher rejects empty batches."
diffuse review feedback REVIEW_ID 2 accept "Unknown product IDs must preserve the total."
diffuse review feedback REVIEW_ID 1 clear
```

The 32 most recent decisions live under that repository's private review
directory. Use one line of at most 500 bytes per reason. Future local reviews
receive the path, decision and operator reason only for matching admitted
text changes, newest first, within 4,000 bytes of paths and reasons. Previous
code and model explanations are omitted. A dismissal provides context and
cannot automatically hide a finding. No PR comment trains the reviewer.

### Rechecking and verifying

After a fix, run `diffuse recheck`. Diffuse looks for open or unverified
findings in the latest result of each local review thread in this checkout.
It follows the same branch across new commits if the reviewed commit is an
ancestor. Detached reviews and older records without a branch need the same
HEAD. If several reviews match, choose one by title. Scripts must disambiguate
with `diffuse review --recheck REVIEW_ID` and the desired review flags.

`diffuse recheck` keeps the original base commit, working-tree mode, excluded
paths and any `--no-local` opt-out. A working-tree review includes new untracked
files. You can override the base with `--base` or include uncommitted changes
with `--working`. Review settings are read again. Path allowances, instructions,
verification and browser access require fresh flags. Preview the full scope
with `diffuse recheck --dry-run --format json`.

Use `diffuse review --working --recheck REVIEW_ID` for a specific earlier
result in this checkout with an explicit new scope. Preview the titles and
locations in a JSON dry run. Diffuse only shares a prior finding if its original
path is available in the disclosed base or head. Withheld findings make an
otherwise completed review partial. Earlier issues must be checked against current
head evidence, even after a move. A previously fixed issue that returns is
`regressed` and counts toward exit code 1. Unverified issues keep the review
partial. Rechecks are limited to 4 KiB of earlier descriptions. For PR
publication Diffuse gets prior findings from GitHub.

Use `--verify` to challenge new findings after a completed review. A fresh
session with the reviewer or your configured verifier rechecks each claim against the same frozen
source, with no browser or new findings. This spends another review budget.
A complete assessment can withdraw a refuted finding. If verification fails
or cannot finish, the review stays partial with the original findings.
Use `diffuse review show REVIEW_ID --all` for withdrawn findings or JSON for
individual checks. No second session runs on a clean or partial first pass.

### What a review looks like

Repeat PR reviews show earlier findings as `fixed`, `persists` or `unverified`.
Persistent issues count toward exit code 1 on completed reviews. Unverified
issues require a partial outcome. JSON retains these assessments in `rechecks`.

Removals show the base line with `(base)` and carry `"removed": true` in JSON.
The terminal and PR summary share the same assessment, priorities,
previous findings and coverage. Incomplete reviews explain what was missing
before the change description. “Changes recommended” includes persistent issues. “No findings recorded” means the reviewer
submitted no accepted findings. Even a completed review can miss defects.

For committed changes, Diffuse links to the pull request when the GitHub
Actions event or explicit PR settings identify the reviewed head commit.
The link needs no token or network lookup. It appears even without
`--publish`. A working tree review stays local. See the
[GitHub guide](github.md) for PR settings.

Findings appear in severity order, then by path and line. Each includes its
location, explanation and a short diff from the captured change. The arrow
marks the cited row. Wide terminals show base and head numbers side by side.
For older records or oversized rows, Diffuse shows the original evidence line.

```text
  Return a nil slice when no names match

  The search handler now sends null for an empty result.

  Changes recommended · 1 issue (1 P1)

  1. [P1] Empty searches return null
    search.go:7
    When no names match, the handler encodes a nil slice as null. Clients
    expect an array. Initialize hits to an empty slice.

    6 6    func find() []string {
    7    -     hits := []string{}
  ›   7  +     var hits []string
    8 8        return hits
    9 9    }

  Coverage   1 of 1 file reviewed
  Review     Working tree · deepseek-v4.1-flash · 34s
  Next       diffuse recheck
```

The footer also lists withheld files and verification when available. Use `--format json` for [cache and retry usage](how-it-works.md#records-and-cost).
Set `NO_COLOR` for plain output. Diffuse escapes terminal controls
in source text and model output.

## Saved reviews

Run `diffuse history` anywhere to browse reviews in your Diffuse home.
It includes automatic PR reviews saved by this machine. GitHub reviews are
grouped by pull request and local rechecks by original review. Each row shows
the title, PR number when available, outcome and age. The selected review's
repository, branch or PR, run and model appear below the list as space permits.
The outcome and age stay in aligned columns on each row. Long titles shorten
to fit. Open a review to see its actions.
Older records may lack repository or branch labels.

| Key | Action |
| --- | --- |
| ⇥ Tab | Cycle through All, Local and GitHub |
| / | Search by title, file, model, repository, branch or PR |
| ↑ ↓ | Select a review or scroll the open result |
| ↵ Enter | Read the matching run, including saved findings and patch excerpts |
| ← → | Move between older and newer runs in a group |
| Esc | Return to the filtered list, clear a search or exit |
| o | Open a GitHub.com PR in a desktop browser. Over SSH, use the terminal link |
| r | Confirm a model recheck for an eligible local review in the current checkout |
| f | Give feedback on a local finding in the current checkout |
| q | Close history |

Opening a result uses no model calls. For reviews published from other
machines, see [GitHub history](github.md#reading-published-reviews).
Piped output and CI list individual runs. `diffuse history --format json`
returns metadata with IDs for saved records. Use `--verbose` on a review
or `review show` to see its ID.

Diffuse saves records at `~/.diffuse/sessions/<checkout>/<id>.json`.
The ID includes the captured change, execution profiles, instructions, rules,
branch, working-tree mode, PR link and prior findings. Surrounding whitespace
in instructions is ignored. For an unchanged completed review, interactive
text output offers to reopen it or run again. Repeating the same request
replaces that record. Scripts and CI always run the requested review.

If two runs with the same ID overlap, the first owns the record and log. The second
prints a warning and still returns its result without saving. Reviews of different
inputs can run concurrently. A saved `running` record reads as `interrupted` after
its process exits. If history fails, the review continues and reports the error.

Records can include up to three nearby lines on either side of a finding.
Protect `~/.diffuse`. They hold no credentials or full source trees. Beside each record,
`<id>.log` keeps up to 64 KiB of recent tool events. An initial `…` marks a truncated log.

`diffuse review show [ID]` reopens a result with its saved PR link, base and
head revisions. Add `--verbose` for usage and the path to its tool log when available. With no ID it
selects the newest review for `HEAD`. A unique prefix of four or more
characters of an ID works. Use `--format json` for scripts.
To preview the review locally without a model call, run
`diffuse review show --format markdown`. The standalone version includes each
explanation inline and omits GitHub links and tracking markers.
For verified reviews, `--all` shows unconfirmed findings separately in text
and Markdown. JSON always includes the verification details. Diffuse keeps
the newest 50 reviews per checkout and deletes older ones as new reviews finish, while feedback and videos persist.
Stop automatic reviews before running `diffuse uninstall --all`. It removes
saved reviews, feedback, videos, config, the machine key and cached Git data.
Revoke the [machine approval](github.md#machine-approval) separately.
It preserves personal rules and the optional browser installation.

## Exit codes

The exit code reports the execution, never whether the code is correct.

| `review` | Meaning |
| --- | --- |
| `0` | Completed with no new or persistent issues |
| `1` | Completed with new or persistent issues |
| `2` | Invalid arguments or no usable reviewer; no model request was made |
| `3` | Preparation, provider, budget, output or validation failure |
| `4` | Partial review, with or without findings |
| `130` | Cancelled |

`review show`: `0` shown, `1` nothing matched, `2` bad arguments or an ambiguous prefix,
`3` unreadable history; a review still running (or killed before finishing) exits `3` (or
`4`) with a message and no result. `doctor`: `0` all checks passed, `1` a check failed,
`2` no usable reviewer, `3` the output could not be
produced. `setup`: `0` ready, `2` bad arguments or a
rejected setting, `3` the config location is unavailable, `130` the list was cancelled
with Esc. `update`: `0` done, no newer release, or manual steps
printed; `1` a release check, download, verification or installation failed; `2` bad
arguments. `update --check` exits `0` whether an update exists and `1` if the check fails.
