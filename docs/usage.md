# Usage

```text
diffuse setup        choose the reviewer (diffuse with your provider key, Claude Code or Codex) and get it ready
diffuse review       review your changes        (review show [ID] reopens a saved one)
diffuse doctor       check the reviewer works, without calling a model
diffuse update       update Diffuse and its own agents; --check only reports Diffuse versions
diffuse uninstall    remove what Diffuse installed; --dry-run shows it first
diffuse paths        show where Diffuse keeps things, and how big they are
diffuse completions  bash | zsh | fish
diffuse version
```

The first `diffuse review` on a new machine runs `setup` for you when you are at a terminal.
`setup` is an arrow-key list (↑/↓ to move, Enter to choose, Esc to cancel) of the three
reviewers: `diffuse` (the built-in reviewer, with your own provider key), `claude` (Claude
Code) and `codex` (Codex). Choosing `diffuse` opens a second list of providers (Anthropic,
OpenAI, OpenRouter, OpenCode, Google, xAI, DeepSeek, Mistral, Ollama, LM Studio, or your
own Chat Completions URL) and asks for a model only when the provider has no default
([configuration](configuration.md#providers)). For Claude Code and Codex it installs
Diffuse's own pinned copy and signs it in ([agents](agents.md)). In a script,
`diffuse setup --reviewer diffuse --provider <id>|custom [--model M] [--endpoint URL]` or
`diffuse setup --reviewer claude|codex [--model M]` asks nothing.

Everything about how a review runs (provider, model, key variable, time and request
budgets, sandbox) lives in the config ([configuration](configuration.md)); `review`'s
flags say what to review, and `--verify` adds the [verification pass](#verification-pass)
for one run.

## Install after the first release (proposed)

**Nothing has been released. These install methods are available only after the first
release is published.** For now, use `./x build` in a source checkout.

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
`arocomputer/diffuse` on GitHub, then updates already-installed managed agents to the
versions pinned by the currently running build, preserving their sign-in. Run it again
after a Diffuse upgrade to pick up the new build's agent pins. It does not install agents
you have not chosen in `setup`.

This explicit command is the only time the CLI contacts GitHub on its own behalf.
There is no background update check; reviews still need no Diffuse service. Managed
agent downloads and explicit review publication have their existing destinations.
`DIFFUSE_RELEASE_URL` overrides the API base URL (default `https://api.github.com`);
offline tests use a literal loopback HTTP server. It does not override vendor agent URLs.

`diffuse update --check` reports the current version, latest version and whether an update
is available, and exits `0` either way. It changes nothing and skips managed agents.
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
unwritable directories get manual steps and exit `0` if agent updates succeed.
Use the original package manager for its installations; no privilege escalation is attempted.

## Housekeeping

Everything Diffuse stores lives in one directory, `~/.diffuse` (or `DIFFUSE_HOME`):
`config.toml`, `agents/` (its own Claude Code and Codex, about 300 MB each) and
`reviews/`. `diffuse paths` prints each location with its size.

`diffuse uninstall` removes the managed agents, the large part, and keeps your config and
saved reviews. `--all` removes those too, and the empty directory. `--dry-run` lists what
would go and removes nothing; without `--yes` it asks first, and from a script it refuses
unless you pass `--yes`. It refuses a `DIFFUSE_HOME` that is `/` or your own home
directory. It never touches an agent you installed yourself, and it cannot remove the
`diffuse` program, which you delete the way you installed it.

`diffuse completions zsh` (or `bash`, `fish`) prints a completion script: for example
`source <(diffuse completions bash)`, or `diffuse completions fish > ~/.config/fish/completions/diffuse.fish`.

## review

```sh
diffuse review                       # committed work on this branch since the merge-base
diffuse review --base origin/main    # against a specific revision
diffuse review --working             # uncommitted changes against HEAD, new files included
diffuse review --instructions "focus on error handling"
diffuse review --verify              # re-check the findings with a second pass
diffuse review --dry-run             # show what would be sent, call nothing
```

| Flag | Meaning |
| --- | --- |
| `--base REV` | Compare against this revision. Default: the repository's default branch, found from local Git metadata (a single remote HEAD); if that is ambiguous you must pass one. Nothing is fetched. |
| `--working` | Review uncommitted work, staged, unstaged and new non-ignored files, against an exact base (default `HEAD`) instead of committed branch work. |
| `--instructions TEXT` | Extra guidance for this run, at most 4000 bytes. Trusted (it is yours, not the repository's), echoed on stderr, and it cannot override the output format or the withheld files. |
| `--format text\|json` | Output format. JSON includes the validated report, reviewer digest, statistics, changed files and exclusions, plus `review_id` when the result was saved to history. |
| `--publish` | Post the result to the GitHub pull request this CI job runs for ([github](github.md)). |
| `--dry-run` | Print the changed files, commentable lines, withheld files, repository guidance and destination, then stop. No model call, no history, and no working profile needed. |
| `--verify` | Run the [verification pass](#verification-pass): the same reviewer re-checks the findings before anything is shown, about one more run. `verify = true` in the config makes it the default. |
| `--allow-path P` / `--exclude-path P` | Send one exact withheld file anyway / withhold one exact file. Repeatable. Allowing a sensitive file can disclose credentials. |

A review sends admitted source to the endpoint or agent you set up. Withheld files
(see [how it works](how-it-works.md#what-is-withheld)) are shown on stderr before the
request, as is `Guidance: .diffuse/rules.md` when the repository has one.

When the reviewed commits say a model wrote them and your reviewer is of the same
family, the other managed agent reviews instead if it is installed and signed in
(`diffuse setup` once for each), and the first line says so:

```text
Reviewing with codex: this change looks anthropic-authored, and a different family often catches more
```

The configured reviewer is the default, not a cage; the saved review's profile names the
one that ran. When no other agent is signed in, `review` prints one more line on stderr
after `Reviewing with ...`:

```text
This change looks anthropic-authored and is reviewed by claude; a different family often catches more.
```

The hint is plain text matching over the commit messages of the reviewed range and the
branch name (`GITHUB_HEAD_REF` when `HEAD` is detached, as in CI): a
`Co-Authored-By: Claude` trailer, "Generated with Claude Code" or a `claude/` branch
read as anthropic; `codex`, `chatgpt` or a `codex/` branch as openai; `gemini` as
google; `copilot`, `cursor` or `devin` as another family. When nothing or more than one
family matches there is no hint, and `--working` input, having no commits, never has
one. The reviewer's family is `claude` for anthropic, `codex` for openai, and for the
`diffuse` reviewer its provider (`anthropic`, `openai` or `google`; a router or custom
endpoint counts as unknown). The `diffuse` reviewer is never chosen as the other family;
it needs a provider and a key.

### Verification pass

`diffuse review --verify`, or `verify = true` in the config, runs the same reviewer a
second time once the first pass has finished, with the first pass's findings in front
of it as a numbered list (path, line, title, explanation and severity, most severe
first, at most 4 KiB) and one short brief: refute each one, reopen the code, follow
callers, look for the guard or test that would make it impossible, and report again,
at the same path and line, only what still has a concrete trigger, with the
candidate's number opening the title (`[2] ...`). A candidate the second pass reports
again under its number at the same path and line stays, worded as the first pass
wrote it (the verifier may reword the rest of the title); one it does not is
**unconfirmed**: kept in the saved record with the verifier's summary, never printed
or posted, and listed by `diffuse review show --all`. Two candidates on one line are
told apart by their numbers. A finding the verifier reports without a valid number, or
with one that names a candidate elsewhere, matches no candidate and is ignored. The
terminal footer and the pull request summary then say `N findings, M unconfirmed`.

It costs about one more review: both passes' requests, tool calls, tokens and time are
counted together, under the same timeout and budgets. Use it where a false finding
costs more than a second run, such as on every pull request in CI; leave it off while
iterating locally. Only a second pass that reached its finish decides anything. If it
fails, stops before finishing (a provider error or a budget, whatever it had read by
then), or finishes partial without having reviewed a candidate's file, nothing is
dropped: the first pass's findings stand, and the footer says `not verified:` with the
reason. A candidate the 4 KiB list could not hold is kept as reported too. Interrupting
the second pass cancels the review like interrupting the first: nothing is shown and
a published run posts only its cancelled check. Verification is off by default.

### Repository guidance

A repository can brief its reviewers by committing `.diffuse/rules.md`: what the code
is for, the conventions a reviewer should know, what matters most and what to leave
alone. It is advice to the reviewer, never configuration: it cannot change which files
are withheld, how a report is validated or what the exclusions are, and it does not
replace `--instructions`, which it follows in the request. Diffuse reads it from the
**base revision** (the branch you compare against; `HEAD` for `--working`), never from
the working tree, so a pull request cannot rewrite the brief for its own review. At
most 8 KiB of UTF-8 text; a larger or non-text file is ignored with one line on stderr
saying why. `--dry-run` lists it as sent, and it is part of the review ID.

```markdown
# Reviewing this repository

This service handles payments. Treat anything that changes amounts, currencies or
rounding as P0 until proven otherwise. Handlers under `api/` must never log a request
body. We use context cancellation everywhere: a goroutine without a ctx is a bug.
Generated files under `gen/` are not reviewed; the generator is.
```

### What a review looks like

A review of this repository by Codex, printed on a terminal (colors not shown):

```text
main…HEAD · 39 files · codex

Partial review · 1 issue in 37 of 39 files   2 files withheld
  AGENTS.md and docs/agents.md were excluded and were not reviewed.

● src/records/records.go:237
  Preserve running records during automatic trimming
  The trim list includes running reviews, sorted by their last update at Begin.
  If 50 newer reviews finish in the same repository while an older review is
  still running, trimming deletes that active review's record. Its eventual
  Finish then fails at s.read(id), permanently losing the result from history.
  Concurrent reuse of an older ID can also race with this deletion. Exclude
  running records from automatic deletion and apply retention to finished
  reviews.

  237 │ os.Remove(s.path(record.ID))

withheld  AGENTS.md, docs/agents.md (agent configuration)
34s · saved as 370f9cbef6156aaa · diffuse review show 370f9cbef6156aaa
```

The header names what was reviewed (the base range or `--working`), how many files
changed and the reviewer (for the `diffuse` reviewer its model, followed by `bash` when
it worked through the sandboxed shell, see [how it works](how-it-works.md#the-sandboxed-bash-tool));
it does not repeat the command's name. The verdict follows the
review's outcome and states coverage as a fact: a clean complete review reads "No issues
found in 37 of 37 files. This is not proof the change is correct."; a partial review
always starts "Partial review ·" and gives the reviewer's reason beneath, indented, even
when the only cause is withheld files; a failed or cancelled review says so with the
reason. Findings come in severity order (P0, P1, P2, unrated), then by path and
line, each as a colored dot and the severity badge (`● P0`), `path:line`, the title, the
explanation wrapped to the terminal width (`COLUMNS` or the terminal size, 80 by
default, at most 100; wide characters count as two columns and a word longer than a
line is broken), and the quoted line behind its line number. The footer lists what was
withheld and why, the elapsed time, token usage when the provider reported it, how the
[verification pass](#verification-pass) went when there was one, the saved review ID
and the command that reopens it. Severity and the summary appear only when the
reviewer reported them: the `diffuse` reviewer does through its tools; Claude Code and
Codex report neither yet, so their findings print unrated.

Off a terminal, or with `NO_COLOR` set, the same lines print without colors or dots and
a rated finding starts `[P0] path:line`, so a log or a coding agent reads it as is:

```text
[P0] src/records/records.go:237
  Trimming can delete a review that is still running
  ...
```

Control, bidirectional and zero-width characters in model or source text are escaped so
it cannot move your cursor, and every line made of model text (the summary, the reason,
titles, explanations, quoted lines) is indented, with the summary and reason collapsed
to one paragraph, so none of it can pass for a verdict line; tabs become spaces.

## Saved reviews

Every review is saved as `~/.diffuse/reviews/<repository>/<id>.json` (private, written
atomically). The ID derives from the pinned input, the reviewer and any instructions, so
reviewing the same input again overwrites one record; a review always runs. A `running`
marker is written first, so a killed run later reads as `interrupted`. If history cannot
be written, the review still runs and says so. Records quote changed source: protect
`~/.diffuse`. They hold no credentials or full source trees. Beside each record,
`<id>.log` keeps what the reviewer itself printed while it ran (an agent's own output,
or the `diffuse` reviewer's tool calls, the last 64 KiB), so an odd or failed review
can be read back; `review` and `review show` print its path on a `log` line.

`diffuse review show [ID]` reopens one with the same output as `review`, the base and
head commits standing in for the range: with no ID, the newest for `HEAD`; a unique
prefix of four or more characters of an ID works; `--all` also lists, under an
`unconfirmed` heading, the findings a [verification pass](#verification-pass) did not
confirm; `--format json` is for scripts (the unconfirmed findings are its
`verification` field). Diffuse keeps
the newest 50 reviews per repository and deletes older ones as new reviews finish, so
there is nothing to clean up. `diffuse uninstall --all` removes them all.

## Exit codes

The exit code reports the execution, never whether the code is correct.

| `review` | Meaning |
| --- | --- |
| `0` | Completed with no findings (not proof the code is safe) |
| `1` | Completed with findings |
| `2` | Invalid arguments or no usable reviewer; no model request was made |
| `3` | Preparation, provider, budget, output or validation failure |
| `4` | Partial review, with or without findings |
| `130` | Cancelled |

`review show`: `0` shown, `1` nothing matched, `2` bad arguments or an ambiguous prefix,
`3` unreadable history; a review still running (or killed before finishing) exits `3` (or
`4`) with a message and no result. `doctor`: `0` all checks passed, `1` a check failed,
`2` no usable reviewer, `3` the agent's configuration or the output could not be
produced. `setup`: `0` ready, `1` install or sign-in failed, `2` bad arguments or a
rejected setting, `3` the config location is unavailable, `130` the list was cancelled
with Esc. `update`: `0` done, no newer release, or manual steps
printed; `1` a release check, download, verification or installation failed; `2` bad
arguments. `update --check` exits `0` whether an update exists and `1` if the check fails.
