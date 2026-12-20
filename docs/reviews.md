# Review local changes

`diffuse review` covers the commits on your branch since it left the default branch.
Your index and working files aren't touched.

## Choose what to review

```sh
diffuse review                       # commits on this branch
diffuse review --base origin/main    # compared with a branch or commit you name
diffuse review --working             # uncommitted edits, new files included
```

A committed review never includes uncommitted edits, so the result always matches
something you can check out. With `--working`, Diffuse compares your files with `HEAD`,
or with `--base`. It skips files Git ignores.

Diffuse uses local Git data to find the default branch. It fetches nothing.
Run `git fetch` first if your copy of the base is old.

## Ask for something specific

```sh
diffuse review --instructions "Check the error paths in the importer."
```

Use this for one review. For advice that should apply every time,
[write rules](guidance.md).

## Keep files out

Keys, `.env` files and agent configuration are [held back](privacy.md#what-is-held-back)
by default. You can hold back another file, or send one that was held back.

```sh
diffuse review --exclude-path testdata/customers.json
diffuse review --allow-path config/example.pem
```

Give the exact path, and repeat the flag for more. **Allowing a sensitive file sends its
contents to your provider.**

## Check a fix

Use `diffuse recheck` on the same branch. If several local reviews still
have findings to check, choose one by title.

```sh
diffuse recheck --dry-run
diffuse recheck
diffuse recheck --working
```

`diffuse recheck` keeps the original base commit, working-tree mode, excluded
paths and any `--no-local` opt-out. A working-tree review includes new untracked
files. You can override the base with `--base` or include uncommitted changes
with `--working`. Review settings are read again. Path allowances, instructions,
verification and browser access require fresh flags. Preview the full scope
with `diffuse recheck --dry-run --format json`.

For scripts, use `diffuse review --working --recheck REVIEW_ID` to choose a
specific saved review with a new scope.

| Status | Meaning |
| --- | --- |
| `fixed` | The current code no longer allows it |
| `persists` | It's still there |
| `regressed` | It was fixed earlier and has come back |
| `unverified` | The reviewer couldn't tell, so the review is partial |

Fixed and persisting findings come with a line from the current code as evidence.

## Get a second opinion

```sh
diffuse review --verify
```

If a completed review has findings, a fresh session tries to disprove each one against
the same code. Diffuse withdraws any findings the session disproves. Verification can
use [a different model](models.md#a-second-opinion) and cost as much as another review.
A clean review doesn't start a second session.

If that session can't finish, you get the original findings in a partial review. See
the withdrawn ones with `diffuse review show --all`.

## Reopen a review

Run `diffuse history` anywhere to browse local and automatic PR reviews saved
on this machine. Opening a result makes no model call. Use the arrows to move
between runs of the same review.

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

To include recent PR summaries from other machines, run
`diffuse history --github OWNER/REPO`. This needs `GH_TOKEN` or a GitHub CLI
sign-in with read access to comments. Diffuse reads up to 300 recent issue
and PR comments. Only reviews saved on this machine have full reports.

For scripts, `diffuse history --format json` lists saved IDs. `diffuse review show`
opens the latest review for the current commit. You can give a unique ID prefix
of at least four characters and request Markdown or JSON.

```sh
diffuse review show
diffuse review show --format markdown
diffuse review show 0123 --format json
```

Diffuse keeps the newest 50 reviews per checkout under `~/.diffuse/sessions`.
Keep that folder private. Reports include excerpts of your code.

## When a review is partial

A partial review lists confirmed findings and explains what prevented completion.

- **A changed file was held back.** Allow it, if it's safe to send.
- **A linked checkout was unavailable.** Check [the access settings](guidance.md#linked-repositories) and preview again.
- **It ran out of time.** Raise the [timeout](settings.md#the-config-file) or review a smaller change.
- **The provider stopped responding.** Run it again.
- **An earlier finding couldn't be checked.** Look at that one yourself.

## When a review won't start

Diffuse stops if it can't capture the whole change. It allows 2,000 files on each side,
64 MiB in total and 4 MiB for any one file. It doesn't support submodules, sparse
checkouts or unresolved conflicts.

The [architecture notes](contributing/architecture.md#capture) have every limit.
