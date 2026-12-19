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

Diffuse finds the default branch from what your checkout already knows and fetches
nothing. Run `git fetch` first if your copy of the base is old.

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

After a review, change the code and recheck the earlier findings.

```sh
diffuse review --working --recheck REVIEW_ID
```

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
the same code. Those it disproves are withdrawn. It can use
[a different model](models.md#a-second-opinion), and it costs up to another review.
A clean review doesn't start a second session.

If that session can't finish, you get the original findings in a partial review. See
the withdrawn ones with `diffuse review show REVIEW_ID --all`.

## Reopen a review

```sh
diffuse review show
diffuse review show 0123
diffuse review show --format markdown
```

With no ID, this opens the newest review of your current commit. The first four
characters of an ID are enough if they're unique. Use `--format json` in a script.

Diffuse keeps the newest 50 reviews for each repository. They're private files under
`~/.diffuse/reviews`, and **they quote your code**, so keep that folder private.

## When a review is partial

A partial review keeps the findings it confirmed and gives its reason.

- **A changed file was held back.** Allow it, if it's safe to send.
- **It ran out of time.** Raise the [timeout](settings.md#the-config-file) or review a smaller change.
- **The provider stopped responding.** Run it again.
- **An earlier finding couldn't be checked.** Look at that one yourself.

## When a review won't start

Diffuse stops if it can't capture the whole change. It allows 2,000 files on each side,
64 MiB in total and 4 MiB for any one file. It doesn't support submodules, sparse
checkouts or unresolved conflicts.

The [architecture notes](contributing/architecture.md#capture) have every limit.
