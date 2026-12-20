# GitHub publishing

To set up pull request reviews, see [Review on your machine](../machine.md) or
[Review in CI](../ci.md). [What Diffuse posts](../comments.md) shows the result.
This guide covers the watcher, publishing and how to run the shared App.

## The watcher

`diffuse up` installs and enables a user service running the same binary
with `up --foreground`. On Linux, systemd starts `diffuse.service` with
your user manager. Enable lingering to keep the user manager running
after logout and start it at boot. On macOS, launchd loads `computer.aro.diffuse` at login
in your GUI session. Both restart on failure. `diffuse down` disables
automatic startup. Stop the service before updating the binary. Follow the
[upgrade steps](../settings.md#upgrading) before running `diffuse up` again.

Use saved provider credentials and GitHub CLI sign-in for background
reviews. Service definitions record executable locations and the Diffuse
home. They never copy shell credentials. In containers or under another
supervisor, run `diffuse up --foreground` directly. A repository-scoped
`GH_TOKEN` with Contents and Pull requests read access works for an already
approved machine. Use `diffuse up --once` for a single sweep.

The local dashboard reads `data/github/activity.json`. It shows the active PR and
selected reviewer, the three most recent publications and hourly publication
counts for the current hour and the preceding 23 hours. The file contains
PR titles, repository names, numbers, model IDs, times, states and issue counts.
It starts collecting when the updated reviewer runs. Failed publication attempts
do not count. Use `diffuse logs` for errors or [doctor](../commands.md#diagnostics-and-upkeep)
to check access.

The watcher checks GitHub directly about a minute after each sweep, using
conditional requests. It skips drafts and forks and processes one PR at a
time. It fetches commits into a private Git directory without checking files
out. The configured provider receives admitted source. The App service
only handles bot authorization. No registration or heartbeat is sent while
idle.

The watcher checks for newer revisions during review and again before
publication. It saves the result before writing to GitHub so it can retry
a failed publication without calling the model again. Failed model runs get up to
three attempts. Check the logs for failures. Stop the watcher and run
`diffuse up --once` to retry exhausted jobs. A new head or a different
target branch starts a new review. Advancing the same base branch alone
doesn't rerun a published review.
A lost response after GitHub accepts a write can still cause a repeated check.

The private machine key, cached Git objects, recent events and pending results live under
`~/.diffuse/data/github/` (or `$DIFFUSE_HOME/data/github/`). Disconnecting removes the local selection and its
saved approval, and preserves history and cached data.

## Machine approval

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

- Diffuse creates one **summary comment** per pull request on the first run and
  edits it in place on later runs. It looks for the hidden `<!-- diffuse:summary -->`
  marker on a comment by the publishing bot. The reviewer supplies a title and
  short description of the change. The author's PR title and description stay
  untouched. A partial review shows a warning with its reason.
  The findings table lists each failure, its priority and a link to the exact
  source line on the reviewed commit. Links use the base for removals and the
  head for additions. Previous findings have their own section with one line
  per finding and a reason only for those that remain.
  "Changes recommended" includes new and persistent issues.
  Expand **Coverage** for issue counts by file and reviewed, partial and withheld paths. The footer
  identifies the review number and short head SHA.
- Diffuse posts one pull request **review** with one inline comment per *new*
  finding. It uses the `COMMENT` event and never approves or requests changes.
  Additions use the head line on `RIGHT` and removals use the base line on `LEFT`.
  Summaries and fallback comments mark removals with `(base)`. A comment starts
  with `🔴 **P0** · **<title>**`, followed by the explanation and a hidden
  `<!-- diffuse:finding:<fingerprint> -->` marker. Unrated findings omit the badge.
  If GitHub rejects an inline position, for example outside the pull request
  diff, Diffuse moves the findings into the review body. To fit GitHub's size
  limit, it shortens explanations evenly and keeps every marker so the next
  run counts each finding as posted. If the titles, locations, recording links
  and markers alone exceed the limit, Diffuse splits the fallback across
  multiple reviews. It skips the review if there are no new findings.
- Diffuse posts one **check run** named `diffuse`. Its one-line title looks like
  `3 issues (1 P0) · 35 of 37 files reviewed`. Partial reviews add the prefix
  "Partial review ·". The check summary includes the standalone review.
  Only a completed review with no findings gets `success`. Findings or a partial
  review give `neutral`. A review that can't finish gets `failure`. Findings alone
  never fail the check. If you press Ctrl-C or the job stops while the model
  works, Diffuse gets a fresh 15-second budget to post only the `cancelled` check.

Before the review, `--publish` reads findings the publishing bot posted on the
pull request. It combines inline comments and findings in review bodies, newest
first by posting time. The reviewer receives up to 4 KiB of this list as data
in `already_reported`, with one `path:line title` entry per finding. Diffuse
strips control characters and limits titles to 160 bytes. It withholds entries
whose original path is absent from both sides of the disclosed snapshot.

The reviewer uses `recheck` to assess each remaining entry against an inspected
line on the current head. The PR summary lists the earlier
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

Before posting, Diffuse checks every page of the pull request's review comments
and reviews. It skips findings whose fingerprint marker the publishing bot
already posted, even if the reviewer reports them again. A person or another
bot can't suppress a finding by copying the marker. The Actions token uses
`github-actions[bot]`. When publishing with an App token, set `DIFFUSE_BOT_LOGIN`
to the App's `<slug>[bot]`.

Diffuse uses the same authorship rule to find the newest summary comment.
If GitHub returns 403 or 404 when editing it, Diffuse creates a new summary
and continues the review count. Other edit errors stop publication to avoid
duplicate summaries.

The [fingerprint](architecture.md#the-report-contract) excludes the line number.
Rerunning on the same head or after unrelated edits above the line won't repeat
an open finding. Diffuse refuses pull requests with more than 10,000 comments
or reviews of one kind because it can't check the full history for duplicates.
There is no `@diffuse review` command and no thread replies yet.

Check out the pull request head. Publication requires committed source.
The CLI rejects `--working --publish` because uncommitted edits have no PR
commit to anchor them to. Before calling the model, Diffuse compares the
captured commit with the job event or `DIFFUSE_GITHUB_SHA`. It also asks
GitHub for the current head immediately before each write, including retries.
If the head changes, publication stops. Earlier writes remain visible.
GitHub handles the head check and the write as separate requests, so a push
can still arrive between them.

Before posting model text, Diffuse neutralizes `@` mentions, Markdown images,
raw `img`, `picture`, `source`, `iframe`, `video` and `audio` tags and HTML comments.
This prevents comments from loading remote content. Diffuse keeps each body
below GitHub's size limit.

## Local workflow exercise

A live reviewer and a loopback GitHub stand-in exercised three revisions of
the synthetic empty-search change. The first review posted one finding.
Moving the declaration preserved the issue at its new line and produced no
duplicate comment. A guard in the caller then earned a `fixed` assessment
with the new caller location. The same summary was updated throughout.
The checks were neutral, neutral and successful. This exercise does not
test GitHub permissions, webhook delivery or real inline comment placement.
Reviews on [#87](https://github.com/arocomputer/diffuse/pull/87) since placed a comment
on the changed line of a real pull request and marked it fixed after a push.

## Optional Diffuse GitHub App

The Worker supports one trusted installation of **Diffuse Agent**. The App
operator [configures the App](#configure-the-app) once. Teams can then use
[an approved machine](../machine.md) or the
[reusable workflow](../../.github/workflows/review.yml) to publish as the bot.
The [regular workflow](../ci.md) remains independent.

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
4. Exercise a disposable PR using the checks in [Connecting a team](../ci.md#try-it-first).
   Verify the bot login, revocation, removal and suspension before expanding
   access. Remove `WORKFLOW_SHA` to disable new Actions exchanges. Revoke existing
   tokens separately.

### Worker operations

The [Worker](../../src/services/index.ts) owns only the two
[routes](../../src/services/wrangler.jsonc) under `api.aro.computer/diffuse`.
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
