# Reviewing pull requests

Choose one automatic reviewer per repository. You can run Diffuse on your
own machine or in [CI](#workflow). Both use the same review engine and
publish directly to GitHub.

## Review on your machine

Install the shared [Diffuse Agent](https://github.com/apps/diffuse-agent) on
the selected repository. The current deployment accepts one trusted GitHub
installation. Use a trusted Linux or macOS account with Git, Bun and the
GitHub CLI installed.

1. Run `diffuse setup`. Keep your current provider or choose one and sign in.
   Select **Automatic** and sign in to GitHub if prompted. On a server, open
   the device link on another computer.
2. Choose a repository. If prompted, [approve the machine](#machine-approval).
   Diffuse tests publishing access by requesting and immediately revoking a
   bot token. This step makes no model calls and publishes nothing.
3. Select **Start now** or run `diffuse up` later. This enables reviews for
   **all connected repositories**, including eligible PRs already open.
   Reviews can incur provider charges and publish to GitHub.

```sh
diffuse status
diffuse status --watch
diffuse logs
diffuse down
diffuse connect github OWNER/REPO
diffuse disconnect github OWNER/REPO
```

`diffuse up` installs and enables a user service running the same binary
with `up --foreground`. On Linux, systemd starts `diffuse.service` with
your user manager. Use a persistent user manager (lingering) to run after
logout and at boot. On macOS, launchd loads `computer.aro.diffuse` at login
in your GUI session. Both restart on failure. `diffuse down` disables
automatic startup. After updating the binary, run `diffuse down` and then `diffuse up`.

Use saved provider credentials and GitHub CLI sign-in for background
reviews. Service definitions record executable locations and the Diffuse
home. They never copy shell credentials. In containers or under another
supervisor, run `diffuse up --foreground` directly. A repository-scoped
`GH_TOKEN` with Contents and Pull requests read access works for an already
approved machine. Use `diffuse up --once` for a single sweep.

Stop automatic reviews before changing the repository list. Disconnecting
removes the local selection and its saved approval. The private machine key,
cached Git objects, recent events and pending results live under
`~/.diffuse/data/github/` (or `$DIFFUSE_HOME/data/github/`). Keep this directory private.
Disconnecting preserves history and cached data. See
[housekeeping](usage.md#housekeeping) for removal.

The local dashboard reads `data/github/activity.json`. It shows the active PR and
selected reviewer, the three most recent publications and hourly publication
counts for the current hour and the preceding 23 hours. The file contains
PR titles, repository names, numbers, model IDs, times, states and issue counts.
It starts collecting when the updated reviewer runs. Failed publication attempts
do not count. Use `diffuse logs` for errors or [doctor](usage.md#diagnostics)
to check access.

The watcher checks GitHub directly about a minute after each sweep, using
conditional requests. It skips drafts and forks and processes one PR at a
time. It fetches commits into a private Git directory without checking files
out. The configured provider receives admitted source. The App service
only handles bot authorization. No registration or heartbeat is sent while
idle.

The watcher checks for superseding revisions during review and again before
publication. It saves a pending result before writing to GitHub so a failed
publish can retry without repeating inference. Failed model runs get up to
three attempts. Check the logs for failures. Stop the watcher and run
`diffuse up --once` to retry exhausted jobs. A new head or a different
target branch starts a new review. Advancing the same base branch alone
doesn't rerun a published review.
A lost response after GitHub accepts a write can still cause a repeated check.

### Machine approval

Only approve trusted machines. A connected machine can publish as the shared
bot throughout the selected repository. A stolen copy of its identity and
approval can do the same until access is revoked.

**GitHub administrators.** Select **Sign with SSH** to approve this machine
with an Ed25519 [GitHub signing key](https://docs.github.com/en/authentication/connecting-to-github-with-ssh/adding-a-new-ssh-key-to-your-github-account)
loaded in your SSH agent. The agent signs the exchange URL, repository,
owner and repository IDs, approver login and ID, and machine public key.
The private signing key stays with your SSH agent. The machine keeps the
signed approval and needs the agent only during enrollment.

The Worker rechecks the repository identity, administrator role and registered
signing key on each exchange. Its `APPROVALS` rate limit allows ten
administrator-based exchanges per minute per client IP at each Cloudflare
location. Explicit machine pins and Actions use independent authentication. To revoke access, remove the signing key
from GitHub, remove the administrator role or remove the repository from the
App installation. These changes can affect other machines. Disconnecting
locally cannot revoke a copied approval.

**App operator.** For machines without a signing key, choose **Request
approval** and share the public registration with the operator. Verify the
machine and numeric owner and repository IDs with the administrator over
a trusted channel. Merge the entry into the Worker's `MACHINE_KEYS` JSON
text variable. The value is `owner ID:repository ID:base64url public key`.
Repeat `diffuse connect github OWNER/REPO` to verify. An explicit entry
takes precedence over administrator approval. Set its value to `disabled`
to block machine access to that repository. Removing an entry allows fresh
or existing administrator approvals again.

Every exchange requires a fresh, single-use Ed25519 assertion valid for
one minute. The Worker checks the installation and grants PR and Checks
write access only to the selected repository. Diffuse requests revocation
after each attempt. Issued tokens can remain valid for up to an hour.
The Worker receives no personal GitHub tokens, provider credentials,
reviewed source or findings.

## Connecting a team

In CI, `diffuse review --publish` uses the job's GitHub token. This path
works independently of the shared App.

Use one reviewed workflow across repositories. Pin the Diffuse version,
select a provider and give the job access to a repository or organization
secret limited to participating repositories. Keep review guidance in
`.diffuse/AGENTS.md` on the base branch. A team that already runs a GitHub
App can supply its installation token and set `DIFFUSE_BOT_LOGIN` to its
bot login. Changing bot identity starts a separate comment history.

Before enabling more repositories, exercise a disposable pull request with
one known bug. Include `synchronize` in the workflow's event types for this
test. Open a draft and confirm the job skips it. Mark it ready and check
the author, inline location, summary and check run. Rerun on the same head
and confirm no duplicate discussion appears. Push a fix and check that
the same summary shows a reassessment. Push during a run and verify that
the old run stops publishing. Also open a ready pull request to check
the `opened` event. Check permissions and event filters if a run is absent.

## Reading published reviews

`diffuse history` lists locally saved reviews across checkouts, including
automatic reviews made with the same Diffuse home. This works offline.

Run `diffuse history --github OWNER/REPO` to browse that repository's saved PR
reviews alongside recent summaries published elsewhere. Diffuse uses
`GH_TOKEN` or your `gh auth login` session on GitHub.com. Your account needs
read access to repository issue comments. The command reads up to the 300
most recently updated issue and PR comments, keeping the latest marked
summary per PR by Diffuse Agent or GitHub Actions. Older PRs may be absent.

GitHub updates the summary in place. Only saved local runs have full reports
and earlier versions. Published summaries stay in memory for the session.
They cannot supply findings or feedback to a model. Press Enter to read one
in the terminal or `o` to visit its PR.

## What it posts

- One **summary comment** per pull request, created on the first run and edited in
  place on every later one, found by a hidden `<!-- diffuse:summary -->` marker on a
  comment by the publisher's own bot login. The reviewer supplies a title and
  short description of the submitted change. The author's PR title and description
  stay untouched. A partial review shows a warning with its reason.
  The findings table lists
  priority, failure and a link to the exact source line on the reviewed commit
  (base for removals, head for additions). Previous findings get their own section.
  “Changes recommended” includes new and persistent issues.
  Expand **Coverage** for issue counts by file and reviewed, partial and withheld paths. The footer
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
  as posted next time. If the titles, locations, recording links and markers
  alone exceed the limit, Diffuse splits the fallback across multiple reviews.
  No review is posted when nothing is new.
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
titles cut at 160 bytes). Diffuse withholds entries whose original path is
absent from both sides of the disclosed snapshot. The reviewer uses `recheck`
to assess each remaining entry against an inspected line on the current head.
The PR summary lists the earlier
finding, its status and the new location and explanation. Persistent issues
count toward the CLI exit code and keep the check neutral without generating a
duplicate inline comment. Unverified entries require a partial review. These are
model assessments. Diffuse leaves the original discussions open.

The list is part of the review ID. If GitHub cannot return the list, the CLI
warns on stderr and continues reviewing the change. If the lookup failed,
disclosure withheld an entry or the 4 KiB limit left out earlier findings,
an otherwise completed review becomes partial. A review that was already
partial keeps its original reason alongside the history limitation. Its
check stays neutral because reassessment is incomplete.

Before posting, Diffuse lists every page of the pull request's existing review comments
and reviews and skips every finding whose fingerprint marker is already there, so a
finding reported again despite the list is still never posted twice. Only a
marker on a comment written by the publisher's own bot login counts (`github-actions[bot]`
for the Actions token; set `DIFFUSE_BOT_LOGIN` to an App's `<slug>[bot]` when publishing
with its token), so neither a person nor another bot can suppress a finding by pasting
one. The same rule finds the newest summary comment. If GitHub returns 403
or 404 when editing it, Diffuse creates a successor and continues the review
count. Other edit errors stop publication to avoid duplicate summaries.
The fingerprint ignores the
line number (see [how it works](how-it-works.md#the-report-contract)), so a re-run on
the same head, or a later run after unrelated edits above the line, does not repeat an
open finding. A pull request with more than 10,000 comments or reviews of one kind is
refused rather than deduplicated against part of its history. There is no
`@diffuse review` command and no thread replies yet.

Check out the pull request head. Publication requires committed source.
The CLI rejects `--working --publish` because uncommitted edits have no PR
commit to anchor them to. Before calling the model, Diffuse compares the
captured commit with the job event or `DIFFUSE_GITHUB_SHA`. It also asks
GitHub for the current head immediately before each write, including retries.
If the head changes, publication stops. Earlier writes remain visible. GitHub handles the head check and the write as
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

Set `GITHUB_REPOSITORY` (`owner/name`), `DIFFUSE_GITHUB_PR` (the pull request
number) and `DIFFUSE_GITHUB_SHA` (its head commit). For GitHub Enterprise,
also set `GITHUB_API_URL` to the HTTPS API endpoint. A committed review of
that head displays the PR link in its terminal report without contacting GitHub.

For `--publish`, also set `GITHUB_TOKEN` and, if the token posts as a user
other than `github-actions[bot]`, `DIFFUSE_BOT_LOGIN`. The token needs permission
to write pull request reviews and, optionally, checks. Without checks permission
the review still posts.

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

## Optional Diffuse GitHub App

The Worker supports one trusted installation of **Diffuse Agent**. The App
operator [configures the App](#configure-the-app) once. Teams can then use
[an approved machine](#review-on-your-machine) or the
[reusable workflow](../.github/workflows/review.yml) to publish as the bot.
The regular workflow above remains independent.

### Connect a repository in Actions

Use a repository selected for the installation. This Actions example uses
OpenAI and a GitHub-hosted runner. Store `OPENAI_API_KEY` as an Actions secret. Only allow
trusted people to push branches and edit workflows in this repository.
Replace `APPROVED_SHA` with the full commit the operator has enabled.

```yaml
name: Diffuse
on:
  pull_request:
    types: [opened, ready_for_review, synchronize, reopened]
permissions:
  contents: read
  id-token: write
jobs:
  review:
    uses: arocomputer/diffuse/.github/workflows/review.yml@APPROVED_SHA
    secrets:
      OPENAI_API_KEY: ${{ secrets.OPENAI_API_KEY }}
```

The job skips drafts and forks. It installs a pinned CLI before checking out
the head and never runs the repository's scripts. The Worker never receives source,
provider credentials or findings. The runner contacts the selected model
provider and publishes directly to GitHub. The job masks and revokes
the installation token on exit. A forced runner shutdown can leave the token
valid until it expires, normally within one hour.

### Configure the App

These steps are for the shared App operator. Teams install the existing App.

1. [Register a GitHub App](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/registering-a-github-app)
   with **Pull requests** and **Checks** set to read and write. Metadata read
   access is automatic. Start with one selected repository. Leave user
   authorization and webhooks disabled. The machine or CI job handles delivery.
2. Set `APP_CLIENT_ID` and `INSTALLATION_ID` on the `diffuse` Worker.
   Use the App's client ID and the numeric installation ID respectively.
   Store the App RSA private key as the secret `APP_PRIVATE_KEY` in PKCS#8
   PEM format. Convert GitHub's download locally, piping it directly to the
   secret store. Never paste the key into a workflow, repository or ticket.

   ```sh
   openssl pkcs8 -topk8 -nocrypt -in "$APP_KEY_FILE" |
     wrangler secret put APP_PRIVATE_KEY --config src/services/wrangler.jsonc
   ```

3. For machine reviews, see [machine approval](#machine-approval).
   For Actions, set `WORKFLOW_SHA` to the reviewed 40-character commit
   of the reusable workflow. Leave `WORKFLOW_SHA` unset to disable Actions exchanges.
4. Exercise a disposable PR using the checks in [Connecting a team](#connecting-a-team).
   Verify the bot login, revocation, removal and suspension before expanding
   access. Remove `WORKFLOW_SHA` to disable new Actions exchanges. Revoke existing
   tokens separately.

### Worker operations

The [Worker](../src/services/index.ts) owns only the two
[routes](../src/services/wrangler.jsonc) under `api.aro.computer/diffuse`.
The API domain belongs to `aro`, which also handles the root with a query
string. Keep preview URLs disabled and query strings redacted. After a
deployment check the API root, `/diffuse/health`, and the setup and callback
redirects. Roll back the Worker version if verification fails. Keep the
routes attached.

In addition to [machine assertions](#machine-approval),
`POST /diffuse/github/token` accepts a signed
[Actions OIDC identity](https://docs.github.com/en/actions/reference/security/oidc)
as a bearer token with the full endpoint URL as its audience. The Worker
verifies GitHub's signature, issuer, time bounds, runner, event and pinned
workflow path and SHA. A Durable Object marks each signed token ID used for
ten minutes, longer than the five-minute redemption window. The Worker
looks up the repository installation, checks the owner and suspension,
and requests a [token](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app)
for the signed repository ID only. Unexpected grants are rejected and
revocation is attempted. The token can write across the selected repository.
If GitHub fails during an exchange, rerun the job for a fresh identity.
A failed exchange still consumes the original identity.

Optional `POST /diffuse/github/webhook` deliveries require
`DIFFUSE_WEBHOOK_SECRET`. The Worker verifies signatures over at most 1 MiB
and discards the events. Setup and callback redirects drop all parameters
and confer no authority.
