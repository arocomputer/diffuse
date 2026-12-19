# Guide the reviewer

Tell Diffuse what matters in your project and it can spend its time there. Rules are
advice. They can't change which files are sent, where they go or how a finding is checked.

## Project rules

Commit a file named `.diffuse/AGENTS.md`. Say what the code is for, what to check and what
to leave alone.

```markdown
# Reviewing this repository

This service handles payments. Check amounts, currencies and rounding against
the invoice total. Handlers under `api/` must never log a request body. Check
that each goroutine stops when its request context is cancelled.
Generated files under `gen/` are not reviewed; the generator is.
```

**Rules and repository settings come from the base revision.** For a branch review
this is the merge base. With `--working` it is normally `HEAD`. A pull request
cannot change the rules for its own review.

## Rules for one folder

Add a file such as `api/.diffuse/AGENTS.md`. Diffuse reads it only when a change touches
that folder. The file at the root comes first, then folders in path order.

All the rules together can be up to 8 KiB. Diffuse tells you when it skips a file, and
`--dry-run` shows the ones it will use.

At each level, Diffuse uses `.diffuse/rules.md` only if `.diffuse/AGENTS.md` is
absent. A root `AGENTS.md` for other tools stays outside the review brief.

## Context files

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

## Linked repositories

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

Use the absolute path that `git rev-parse --show-toplevel` prints for each checkout. For a published review, granting the source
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

## Personal rules

Put your own preferences in `~/.diffuse/AGENTS.md`, up to 8 KiB. They apply to every local
review and are never used for reviews posted to a pull request.

```markdown
Explain the failing input first. I don't need a suggested fix.
```

When advice conflicts, `--instructions` wins, then your personal rules, then the
project's. Rules are sent to your provider, so leave secrets out of them.

## Feedback on a finding

Run `diffuse feedback`, or press `f` in [history](reviews.md#reopen-a-review).
Select a finding and say why you agree or disagree.

For scripts, get the ID with `diffuse history --format json`. Number findings
from 1 in the order the review lists them.

```sh
diffuse feedback REVIEW_ID 1 dismiss "The dispatcher rejects empty batches."
diffuse feedback REVIEW_ID 2 accept "Unknown product IDs must preserve the total."
diffuse feedback REVIEW_ID 1 clear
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
