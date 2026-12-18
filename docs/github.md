# Reviewing pull requests in CI

`diffuse review --publish` runs the review where your code already is, a CI job, and
posts the result to the pull request. It needs no server, webhook, database or public
endpoint: the job uses its own `GITHUB_TOKEN`, and your model key stays
in your CI secrets. The hosted GitHub App's endpoints are live at
`api.aro.computer/diffuse`, but the App is not registered yet, so it posts nothing; this
workflow is the way to publish today.

## What it posts

- One **summary comment** per pull request, created on the first run and edited in
  place on every later one, found by a hidden `<!-- diffuse:summary -->` marker on a
  comment by the publisher's own bot login. The reviewer supplies a title and
  short description of the submitted change. The author's PR title and description
  stay untouched. A partial review shows a warning with its reason.
  The findings table lists
  priority, failure and a link to the exact source line on the reviewed commit
  (base for removals, head for additions). Previous findings get their own section.
  Expand **Coverage** for reviewed, partial and withheld paths. The footer
  identifies the review number and short head SHA.
- One pull request **review** (event `COMMENT`, never an approval or a change request)
  with one inline comment per *new* finding. Additions use the head line (`RIGHT`)
  and removals use the base line (`LEFT`). Summaries and fallback comments mark
  removals with `(base)`. A comment
  starts `🔴 **P0** · **<title>**` (no badge when unrated), then the explanation, then a
  hidden `<!-- diffuse:finding:<fingerprint> -->` marker. If GitHub rejects the inline
  lines (for example a line outside the pull request diff), the findings are moved into
  the review body so none are lost; when that body would pass GitHub's size limit, each
  explanation is shortened evenly and every marker is kept, so the findings still count
  as posted next time. No review is posted when nothing is new.
- One **check run** named `diffuse` with a one-line title such as
  `3 issues (1 P0) · 35 of 37 files reviewed`, prefixed "Partial review ·" when the
  review is partial. The check summary includes the standalone review. The conclusion
  is `success` only for a completed review with no findings, `neutral` for findings
  or a partial review, `failure` when the review could not complete, and
  `cancelled` when cancelled. Findings
  never fail the check by themselves. A cancelled run (Ctrl-C or a job stop while the
  model works) posts only the check, on a fresh 15-second budget.

Before the review, `--publish` reads the findings its own bot already posted on the
pull request (inline comments and folded review bodies merged newest first by posting
time, at most 4 KiB) and gives the reviewer the list as data in its request
(`already_reported`, one `path:line title` entry each, control characters stripped and
titles cut at 160 bytes). The reviewer uses `recheck` to assess each entry
against an inspected line on the current head. The PR summary lists the earlier
finding, its status and the new location and explanation. Persistent issues
count toward the CLI exit code and keep the check neutral without generating a
duplicate inline comment. Unverified entries require a partial review. These are
model assessments. Diffuse leaves the original discussions open.

The list is part of the review ID. If GitHub cannot be read at that point, the
review runs without the list and one line on stderr says so. The recheck covers
only entries included in the bounded list.

Before posting, Diffuse lists every page of the pull request's existing review comments
and reviews and skips every finding whose fingerprint marker is already there, so a
finding reported again despite the list is still never posted twice. Only a
marker on a comment written by the publisher's own bot login counts (`github-actions[bot]`
for the Actions token; set `DIFFUSE_BOT_LOGIN` to an App's `<slug>[bot]` when publishing
with its token), so neither a person nor another bot can suppress a finding by pasting
one; the same rule finds the summary comment: the newest one is edited, and one this
login cannot edit is left alone and a new one created, which later runs edit in its
place. The fingerprint ignores the
line number (see [how it works](how-it-works.md#the-report-contract)), so a re-run on
the same head, or a later run after unrelated edits above the line, does not repeat an
open finding. A pull request with more than 10,000 comments or reviews of one kind is
refused rather than deduplicated against part of its history. There is no
`@diffuse review` command and no thread replies yet.

Check out the pull request head. Diffuse compares the reviewed commit with the
job event or `DIFFUSE_GITHUB_SHA`, then asks GitHub for the current head immediately
before each write, including retries. If the head changes, publication stops.
Earlier writes remain visible. GitHub handles the head check and the write as
separate requests, so a push can still race a write.

Model-written text has `@` mentions, Markdown images, raw `img`,
`picture`, `source`, `iframe`, `video` and `audio` tags and HTML comments neutralized
before it is posted, so no remote content is fetched from a comment, and every body is
bounded below GitHub's size limit.

## Workflow

```yaml
name: Diffuse
on:
  pull_request:
    types: [opened, ready_for_review]    # add synchronize to review every push
permissions:
  contents: read
  pull-requests: write
  checks: write
concurrency:                             # one review per pull request at a time
  group: diffuse-${{ github.event.pull_request.number }}
  cancel-in-progress: true

jobs:
  review:
    if: github.event.pull_request.draft == false && github.event.pull_request.head.repo.full_name == github.repository
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e
        with:
          go-version: '1.27.5'
          cache: false
      - uses: oven-sh/setup-bun@0c5077e51419868618aeaa5fe8019c62421857d6
        with:
          bun-version: '1.4.5'
          no-cache: true
      - name: Install Diffuse
        run: go install github.com/arocomputer/diffuse@COMMIT
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false
      - name: Configure
        run: diffuse setup --provider openai
      - name: Review
        run: diffuse review --base "origin/$BASE_REF" --publish
        env:
          BASE_REF: ${{ github.event.pull_request.base.ref }}
          OPENAI_API_KEY: ${{ secrets.OPENAI_API_KEY }}
          GITHUB_TOKEN: ${{ github.token }}
```

Use this template only where people who can change workflows are trusted with
the model key. It skips drafts and forks. Keep installation ahead of checkout
and never run the PR's scripts with this token.

The `concurrency` block matters: publishing is not serialized by Diffuse, so two runs on one pull request at once could post a second summary or lose a review count.

`--base origin/<base>` makes the review cover exactly the pull request's diff (changes
since the merge-base). `fetch-depth: 0` is needed so the merge-base exists. There is no
tagged release yet, so the install line builds from source: replace `COMMIT` with a
commit SHA you have reviewed. The workflow is an untested template (this repository's tests use a fake GitHub API, not a real runner), and a private repository needs
`GOPRIVATE` and credentials for `go install`.

Configure the provider with `diffuse setup --provider <id>` and pass its key to
the review step as a CI secret. Use a trusted runner and treat repository
content as untrusted.

## Other CI systems

Set `GITHUB_TOKEN`, `GITHUB_REPOSITORY` (`owner/name`), `DIFFUSE_GITHUB_PR` (the pull
request number), `DIFFUSE_GITHUB_SHA` (its head commit) and optionally `GITHUB_API_URL`
(GitHub Enterprise; must be HTTPS) and `DIFFUSE_BOT_LOGIN` (the login the token posts
as, when it is not `github-actions[bot]`). The token needs permission to write pull
request reviews and, optionally, checks. Without checks permission the review still posts.

## Limits

Fork pull requests get a read-only `GITHUB_TOKEN` and no secrets, so publication fails
or the model key is missing there. With `synchronize` enabled, each push gets a
fresh review of the full change. Only the latest run appears in the summary.

## Local workflow exercise

A live reviewer and a loopback GitHub stand-in exercised three revisions of
the synthetic empty-search change. The first review posted one finding.
Moving the declaration preserved the issue at its new line and produced no
duplicate comment. A guard in the caller then earned a `fixed` assessment
with the new caller location. The same summary was updated throughout.
The checks were neutral, neutral and successful. This exercise does not
test GitHub permissions, webhook delivery or real inline comment placement.

## Browser recordings

For an isolated test deployment, [browser review](browser.md) can add a
**Watch reproduction** link to a finding, including when GitHub rejects
the inline position and Diffuse falls back to the review body. Configure
`--site` and `--video-url` explicitly. The latter must point to an HTTPS
directory served by your own artifact infrastructure. Keep source, provider
keys and repository credentials out of the test deployment. Diffuse does
not start the build, upload recordings or give the browser the GitHub token.
