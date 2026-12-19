# Review in CI

Run Diffuse in a job for each pull request and it posts the review with that job's
GitHub token. You don't need to install a GitHub App.

## GitHub Actions

Save your provider key as a repository secret, then add this as
`.github/workflows/diffuse.yml`.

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
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5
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

Replace `COMMIT` with the full ID of a Diffuse commit you've looked at, as there's no
release yet. For another provider, change the name in **Configure** and the
[key variable](providers.md#api-keys) in **Review**.

This exact file is a starting point, so [try it on a test pull request](#try-it-first).

## Why it's written this way

- **`fetch-depth: 0`** fetches the history Diffuse needs to find where the branch started.
- **`concurrency`** stops two runs from posting at the same time. Diffuse doesn't guard
  against that itself.
- **Diffuse is installed before the checkout**, and the job never runs the pull request's own
  scripts. Keep it that way, because the job holds your model key.
- **Drafts and forks are skipped.** GitHub gives a fork's pull request no secrets and
  a token that can't comment.

Anyone who can change workflows in the repository can reach that key. Only use this where
you trust them with it.

## Try it first

Open a draft pull request with one bug you know about.

1. Check that the draft is skipped. Mark it ready and look for the
   [summary, comment and check](comments.md).
2. Run the job again. It shouldn't repeat the comment.
3. Add `synchronize` to the workflow's types, push a fix and check that the summary
   marks the bug as fixed.

If no run appears, check the event types and the job's permissions.

## Across several repositories

Use the same workflow and Diffuse commit everywhere, with an organization secret limited to
those repositories. Put what's different about each one in its
[project rules](guidance.md#project-rules).

If you have your own GitHub App, pass its installation token as `GITHUB_TOKEN` and set
`DIFFUSE_BOT_LOGIN` to its login, such as `my-app[bot]`. Diffuse recognizes its earlier
comments by that login, so changing it starts a new history.

## Other CI systems

Set these for the job, then run `diffuse review --base BASE --publish` from a checkout of
the pull request's latest commit.

| Variable | Value |
| --- | --- |
| `GITHUB_REPOSITORY` | `owner/name` |
| `DIFFUSE_GITHUB_PR` | The pull request's number |
| `DIFFUSE_GITHUB_SHA` | Its latest commit |
| `GITHUB_TOKEN` | A token that can write pull request reviews, and checks if you want them |
| `DIFFUSE_BOT_LOGIN` | The token's login, unless it's `github-actions[bot]` |
| `GITHUB_API_URL` | GitHub Enterprise only: its HTTPS API address |

## Post as Diffuse Agent

The shared App has a reusable workflow that comments as Diffuse Agent. It's open to
[one GitHub installation](machine.md) for now, and the App's operator has to enable the
workflow commit you use. The [App notes](contributing/github.md#connect-a-repository-in-actions)
have the setup.
