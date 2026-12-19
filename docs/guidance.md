# Guide the reviewer

Tell Diffuse what matters in your project and it can spend its time there. Rules are
advice. They can't change which files are sent, where they go or how a finding is checked.

## Project rules

Commit a file named `.diffuse/rules.md`. Say what the code is for, what to check and what
to leave alone.

```markdown
# Reviewing this repository

This service handles payments. Check amounts, currencies and rounding against
the invoice total. Handlers under `api/` must never log a request body. Check
that each goroutine stops when its request context is cancelled.
Generated files under `gen/` are not reviewed; the generator is.
```

**Rules come from the branch you compare against**, or from `HEAD` with `--working`. A pull
request can't rewrite the rules for its own review, and new rules take effect once they're
merged.

## Rules for one folder

Add a file such as `api/.diffuse/rules.md`. Diffuse reads it only when a change touches
that folder. The file at the root comes first, then folders in path order.

All the rules together can be up to 8 KiB. Diffuse tells you when it skips a file, and
`--dry-run` shows the ones it will use.

## Personal rules

Put your own preferences in `~/.diffuse/rules.md`, up to 8 KiB. They apply to every local
review and are never used for reviews posted to a pull request.

```markdown
Explain the failing input first. I don't need a suggested fix.
```

When advice conflicts, `--instructions` wins, then your personal rules, then the
project's. Rules are sent to your provider, so leave secrets out of them.

## Feedback on a finding

Say why a finding was right or wrong. Number findings from 1, in the order the review
lists them.

```sh
diffuse review feedback REVIEW_ID 1 dismiss "The dispatcher rejects empty batches."
diffuse review feedback REVIEW_ID 2 accept "Unknown product IDs must preserve the total."
diffuse review feedback REVIEW_ID 1 clear
```

Later local reviews see your reason when the same file changes again. Dismissing a
finding gives the reviewer context. It doesn't hide the finding, so it can still come back
if the code has changed.

Diffuse keeps your 32 most recent decisions for each repository on your computer. A
reason can be up to 500 bytes, on one line. Comments on a pull request aren't used.

## Review without them

```sh
diffuse review --no-local
```

This leaves out your personal rules and feedback for one review. Project rules still apply.
