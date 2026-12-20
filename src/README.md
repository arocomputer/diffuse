# Source map

The root `main.go` delegates to `cli`. Follow a review from
[the command](cli/review/review.go) to [preparation](engine/prepare.go),
[the loop](harness/review.go) and [validation](engine/report/validate.go).

The CLI separates [flags](cli/review/flags.go), [model selection](cli/review/models.go), [local output](cli/review/output.go)
and [PR publishing](cli/review/publish.go). The [review ID](store/sessions/identity.go)
identifies saved results by the prepared request, scope and execution profiles. [History](store/sessions/sessions.go)
serializes record and log updates across processes. Model calls run outside the lock.
The [history browser](cli/review/browser.go) opens saved reports through the
review renderer. When requested, [GitHub history](runner/history.go) reads
published summaries with the operator's account.

| Package | Responsibility |
| --- | --- |
| `cli` | Dispatch commands and report exit status |
| `cli/watch`, `cli/service` | Automatic review commands, process lock, [status](cli/watch/status.go), logs and native user services |
| `runner` | Machine registration, GitHub polling, isolated Git objects, [local activity](runner/activity.go) and publication retries |
| `cli/review` | Capture options, preview, saved reviews, rendering and publication |
| `cli/manage`, `cli/complete`, `cli/term` | Reviewer settings, sign-in, provider verification, doctor, local installation, completions and terminal output |
| `harness` | Configure one provider per session, assemble the brief, run bounded turns and dispatch complete batches |
| `harness/tools` | Read, search and diff frozen source, check evidence, record findings and measure coverage |
| `engine` | Prepare the change, validate the result and derive the view for renderers |
| `engine/capture` | Git, frozen source, diffs, [local excerpts](engine/capture/excerpts.go), guidance and disclosure filtering |
| `engine/report` | Pure change identity, finding, fingerprint and report contracts |
| `store/config`, `store/home`, `store/sessions` | Operator settings, model catalog cache, saved credentials, private file writes and local history |
| `publish/github` | GitHub API, duplicate suppression, summaries, inline comments and checks |

The [Diffuse Worker](services/index.ts) handles GitHub App requests separately
from the CLI. See
[Worker operations](../docs/contributing/github.md#worker-operations) for deployment status.

## Boundaries

[The import check](../scripts/check/main.go) enforces the allowed dependencies.
The engine never imports the harness, CLI, storage or publisher. Capture may
import the report contract. Review tools use capture and report for source
and findings. The optional [browser](harness/tools/browser.go) uses store/home
for private recordings and an embedded [driver](harness/tools/browser.mjs).
The [verification pass](engine/verify.go) uses a separate session over the same snapshot.
The [conversation](harness/provider.go) keeps the transcript. It cannot dispatch a tool or mark a
review complete. The publisher uses validated results. The GitHub token stays out
of the harness.

## Editing the harness

- Change judgment in [brief.md](harness/brief.md) and first-turn data in
  [brief.go](harness/brief.go). Ranked locations come from
  [rank.go](engine/capture/rank.go) and Go navigation hints from
  [leads.go](engine/capture/leads.go). The review loop in
  [review.go](harness/review.go) tracks inspection progress.
- Change provider configuration in [client.go](harness/client.go), presets
  in [the generator](../scripts/providers/main.go), turns and retries in
  [provider.go](harness/provider.go), request bodies in [transport.go](harness/transport.go)
  and what stays in the transcript in [history.go](harness/history.go).
  [agent.go](harness/agent.go) runs the Claude provider in their place.
  [ChatGPT sign-in](harness/chatgpt.go) uses [locked session storage](store/config/plan.go).
- Register tools in [tools.go](harness/tools/tools.go). Search windows and patch
  numbering live in [search.go](engine/capture/search.go) and [diff.go](engine/capture/diff.go).
  Follow function references in [references.go](engine/capture/references.go).
  Reassess earlier PR findings in [recheck.go](harness/tools/recheck.go).
  Track returned ranges in [coverage.go](harness/tools/coverage.go) and citation
  checks in [finding.go](harness/tools/finding.go) and
  [caller.go](engine/capture/caller.go). Keep final report
  validation independent of the model protocol.
- Keep code in its owning package with focused matching `_test.go` files.
  See [development](../docs/contributing/development.md) for checks.
