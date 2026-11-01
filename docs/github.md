# Reviewing pull requests in CI

`diffuse review --publish` runs the review where your code already is, a CI job, and
posts the result to the pull request. It needs no server, webhook, database or public
endpoint: the job uses its own `GITHUB_TOKEN`, and your model key or agent login stays
in your CI secrets. A hosted GitHub App with webhooks is a separate, later piece.

## What it posts

- One pull request **review** (event `COMMENT`, never an approval or a change request)
  with an inline comment per finding on the added line it concerns. If GitHub rejects
  the inline lines (for example a line outside the pull request diff), the findings are
  moved into the review body so none are lost.
- One **check run** named "Diffuse": `success` for a completed review with no findings,
  `neutral` for findings or a partial review, `failure` when the review could not
  complete, `cancelled` when cancelled. Findings never fail the check by themselves.
  A cancelled run posts no review.
- Posting is idempotent: the review carries a hidden marker with the review ID, so
  re-running the job on the same commit and profile posts nothing new.

It refuses to publish unless the reviewed commit is the pull request's current head,
so check out the head commit, not the merge commit. Model-written text has `@` mentions,
remote images and HTML comments neutralized before it is posted.

## Workflow

```yaml
name: Diffuse
on:
  pull_request:
permissions:
  contents: read
  pull-requests: write
  checks: write

jobs:
  review:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@v4          # pin to a commit SHA in your repository
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
      - uses: actions/setup-go@v5
        with:
          go-version: stable
      - name: Install Diffuse
        run: go install github.com/arocomputer/diffuse/src/cli@COMMIT && mv "$(go env GOPATH)/bin/cli" /usr/local/bin/diffuse
      - name: Configure
        run: >-
          diffuse init --endpoint "$MODEL_ENDPOINT" --model "$MODEL"
        env:
          MODEL_ENDPOINT: ${{ vars.DIFFUSE_ENDPOINT }}
          MODEL: ${{ vars.DIFFUSE_MODEL }}
      - name: Review
        run: diffuse review --base "origin/${{ github.event.pull_request.base.ref }}" --publish
        env:
          DIFFUSE_API_KEY: ${{ secrets.DIFFUSE_API_KEY }}
          GITHUB_TOKEN: ${{ github.token }}
```

`--base origin/<base>` makes the review cover exactly the pull request's diff (changes
since the merge-base). `fetch-depth: 0` is needed so the merge-base exists. There is no
tagged release yet, so the install line builds from source: replace `COMMIT` with a
commit SHA you have reviewed. The workflow is an untested template (this repository's tests use a fake GitHub API, not a real runner), and a private repository needs
`GOPRIVATE` and credentials for `go install`.

For an agent instead of an API key, run
`diffuse init --kind claude` (Diffuse downloads its pinned copy; `diffuse setup --reviewer claude` also signs it in, which a CI job cannot do interactively, so use a key: forward `pass_env = ["ANTHROPIC_API_KEY"]`);
GitHub-hosted runners have no bubblewrap by default, so install it or set
`sandbox = "none"` knowing the consequences ([agents](agents.md)). Use a runner you
trust with the repository, because the reviewed code is untrusted input to the model.

## Other CI systems

Set `GITHUB_TOKEN`, `GITHUB_REPOSITORY` (`owner/name`), `DIFFUSE_GITHUB_PR` (the pull
request number), `DIFFUSE_GITHUB_SHA` (its head commit) and optionally `GITHUB_API_URL`
(GitHub Enterprise; must be HTTPS). The token needs permission to write pull request
reviews and, optionally, checks. Without checks permission the review still posts.

## Limits

Fork pull requests get a read-only `GITHUB_TOKEN` and no secrets, so publication fails
or the model key is missing there; this is GitHub's design. Findings are not tracked
across pushes: each new head gets a fresh review. Comments appear once per head even if
a defect persists.
