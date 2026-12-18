# Usage

```text
diffuse setup        choose a provider and model
diffuse settings     switch models, manage provider keys and set a review timeout
diffuse auth         login, list, check, logout or migrate saved keys
diffuse review       review your changes        (review show [ID] reopens a saved one)
diffuse doctor       check the reviewer works, without calling a model
diffuse update       update Diffuse. --check only reports Diffuse versions
diffuse uninstall    remove reviews, keys, cache and config with --all. --dry-run shows it first
diffuse paths        show where Diffuse keeps things, and how big they are
diffuse completions  bash | zsh | fish
diffuse version
```

On a terminal the first review offers setup. Choose a provider and supply a
model if it lacks a default. For scripts use `diffuse setup --provider <id>`
with optional `--model M`. A custom provider needs both `--model M` and
`--endpoint URL`. Run `diffuse doctor` to check the setup without calling a
model. Use [diffuse auth login](configuration.md#save-a-provider-key) to add a provider key and `diffuse auth list` to see saved accounts.

Use [diffuse settings](configuration.md#reviewer-settings) to change your default
without replacing your shortlist or timeout. Use `diffuse settings --refresh`
to fetch model metadata. For a local key check without contacting a provider,
run `diffuse auth check --offline`.

## Install after the first release (proposed)

**Nothing has been released. These install methods are available only after the first
release is published.** For now, use `go build .` in a source checkout.

Download a published `v0.MINOR.PATCH` archive for `linux` or `darwin`, on `amd64` or
`arm64`. For example, after a future `v0.1.0` release on macOS arm64:

```sh
version=v0.1.0
archive="diffuse_${version}_darwin_arm64.tar.gz"
base="https://github.com/arocomputer/diffuse/releases/download/${version}"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/$archive"
curl --fail --location --proto '=https' --proto-redir '=https' -O "$base/SHA256SUMS"
grep -F "  $archive" SHA256SUMS | sha256sum --check --strict
# Verify the manifest's cosign signature as described in Development before extracting.
tar -xzf "$archive"
mkdir -p "$HOME/.local/bin"
install -m 755 "${archive%.tar.gz}/diffuse" "$HOME/.local/bin/diffuse"
```

Use `sha256sum` (GNU coreutils on macOS) and follow the exact
[cosign verification steps](development.md#releasing). Each archive also carries
`LICENSE`, `NOTICE` and `TRADEMARKS.md`; preserve them when redistributing.

Alternatively, with the Go version in `go.mod`, after the first release:

```sh
mkdir -p "$HOME/.local/bin"
GOBIN="$HOME/.local/bin" go install github.com/arocomputer/diffuse@v0.1.0
```

Put `$HOME/.local/bin` on `PATH` for either method. Package-manager support is undecided.

## update

`diffuse update` explicitly checks the latest published release of
`arocomputer/diffuse` on GitHub. There is no background update check.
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

The CLI does **not** verify the manifest's cosign signature. Checksums detect corruption;
manual [signature verification](development.md#releasing) authenticates the manifest to
the release workflow. An install run through a symlink (the binary or any parent
directory, as found from the command you ran and `PATH`), a path that does not match the
running executable, known system/package-manager directories, Go installations and
unwritable directories get manual steps and exit `0`.
Use the original package manager for its installations; no privilege escalation is attempted.

## Housekeeping

`diffuse paths` lists the config, saved keys and review history under `~/.diffuse`
(or `DIFFUSE_HOME`) with their sizes. Preview deletion with
`diffuse uninstall --dry-run`. Use `diffuse uninstall --all` to delete the
config, saved keys and saved reviews. The command asks for confirmation unless you pass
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
| `--format text\|markdown\|json` | Markdown includes the change title, description, findings and expandable coverage. Dry runs support text and JSON only. JSON includes the validated report, reviewer digest, statistics, changed files and exclusions, plus `review_id` when the result was saved to history. |
| `--publish` | Post the result to the GitHub pull request this CI job runs for ([github](github.md)). |
| `--dry-run` | Print the changed files, commentable lines, withheld files, repository guidance and destination, then stop. No model call, no history, and no working profile needed. |
| `--allow-path P` / `--exclude-path P` | Send one exact withheld file anyway / withhold one exact file. Repeatable. Allowing a sensitive file can disclose credentials. |

A review sends admitted source to the endpoint you set up. Withheld files
(see [how it works](how-it-works.md#what-is-withheld)) are shown on stderr before the
request, as is `Guidance: .diffuse/rules.md` when the repository has one.

The [provider worker](configuration.md#provider-protocols) needs Bun and a
streaming endpoint. Branch names and commit messages cannot select a provider.

### Repository guidance

A repository can brief its reviewers by committing `.diffuse/rules.md`: what the code
is for, the conventions a reviewer should know, what matters most and what to leave
alone. It is advice to the reviewer, never configuration: it cannot change which files
are withheld, how a report is validated or what the exclusions are, and it does not
replace `--instructions`, which it follows in the request. Diffuse reads it from the
**base revision** (the branch you compare against; `HEAD` for `--working`), never from
the working tree, so a pull request cannot rewrite the brief for its own review. At
most 8 KiB of UTF-8 guidance is included across the repository. Diffuse also reads
directory rules such as `api/.diffuse/rules.md` when admitted changes touch that
subtree. The root gets priority, followed by directory rules in path order. Directory
names count toward the limit. Disclosure filters apply before rules enter the brief.
The CLI explains skipped rules. `--dry-run` lists it as sent, and it is part of the review ID.

```markdown
# Reviewing this repository

This service handles payments. Check amounts, currencies and rounding against
the invoice total. Handlers under `api/` must never log a request body. Check
that each goroutine stops when its request context is cancelled.
Generated files under `gen/` are not reviewed; the generator is.
```

### What a review looks like

Repeat PR reviews show earlier findings as `fixed`, `persists` or `unverified`.
Persistent issues count toward exit code 1 on completed reviews. Unverified
issues require a partial outcome. JSON retains these assessments in `rechecks`.

Removals show the base line with `(base)` and carry `"removed": true` in JSON.
The header shows a suggested change title, range and model. A short description
precedes the verdict and coverage. Partial reviews explain what was missing.
“No findings recorded” means the reviewer submitted no accepted findings.
Even a completed review can miss defects. Findings appear in severity order,
then by path and line. An example in plain
text follows.

```text
  Return a nil slice when no names match
  main…HEAD · deepseek-v4.1-flash

  The search handler now sends null for an empty result.

1 issue · 1 of 1 file reviewed

[P1] Empty searches return null
  search.go:7
  When no names match, the handler encodes a nil slice as null. Clients
  expect an array. Initialize hits to an empty slice.

  See handler.go:8.

  7 │ var hits []string
```

The footer lists withheld files, elapsed time, token counts when available and
the saved review ID. Set `NO_COLOR` for plain output. Source text and model
output are escaped and indented to keep them distinct from status lines.

## Saved reviews

Every review is saved as `~/.diffuse/reviews/<repository>/<id>.json` (private, written
atomically). The ID derives from the pinned input, the reviewer and any instructions, so
reviewing the same input again overwrites one record; a review always runs. A `running`
marker is written first, so a killed run later reads as `interrupted`. If history cannot
be written, the review still runs and says so. Records quote changed source: protect
`~/.diffuse`. They hold no credentials or full source trees. Beside each record,
`<id>.log` keeps the last 64 KiB of tool events.

`diffuse review show [ID]` reopens one with the same output as `review`, the base and
head commits standing in for the range: with no ID, the newest for `HEAD`; a unique
prefix of four or more characters of an ID works. Use `--format json` for scripts.
To preview the review locally without a model call, run
`diffuse review show --format markdown`. The standalone version includes each
explanation inline and omits GitHub links and tracking markers.
For older records with a `verification` field, `--all` also shows unconfirmed
findings. Diffuse keeps
the newest 50 reviews per repository and deletes older ones as new reviews finish, so
there is nothing to clean up. `diffuse uninstall --all` removes them all.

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
