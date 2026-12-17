# A review harness for Diffuse

**Decided for the rewrite.** GitHub pull request review comes first. The stack is
TypeScript on Bun and Go. The OpenAI API worker and explicit routing are implemented. The end-to-end milestone below is proposed. See the
[roadmap](../ROADMAP.md) for priorities and [how it works](how-it-works.md) for
the current build.

## The first review worth shipping

Open a ready pull request or take it out of draft. A job in CI reviews the change
against its surrounding code. The author gets a short summary and inline comments
only where Diffuse can explain a concrete regression. A rerun updates the summary
and skips findings already posted. Local working-tree review stays outside this
milestone.

Consider a change to a Go function that returns `nil` for an empty result where it
used to return an empty slice. The diff alone can't tell us whether that matters.

> **Empty searches now return `null`**
>
> When there are no matches, this branch returns a nil slice. The search handler in
> `handler.go` passes it straight to the JSON encoder, so clients receive `null`.
> The endpoint promises an array even when the result is empty.

Post that on the changed slice declaration after reading the handler and the contract.
Run the identical diff in a second repository where the handler normalizes nil slices
to empty arrays. That review should have no findings. The [defect](../evals/defects/empty-search/case.json) and
[guarded case](../evals/traps/empty-search/case.json) test
whether context changes the reviewer's judgment.

## What Diffuse owns

Keep one read-only review session per change. Diffuse chooses the context, exposes
the tools, enforces the budget, records evidence and decides when the review is
complete. The model chooses which leads to investigate.

1. **Prepare.** Use the connection and model selected by the operator. Capture
   the PR head and its merge base, apply disclosure rules to both and bind the
   review to the full captured identity. Start with the diff, changed paths and base
   revision guidance. Treat source and prior comments as untrusted data.
2. **Investigate.** Give the model `search` and `read` over the admitted snapshot.
   Follow a changed symbol to callers, tests or contracts. Compare the old behavior
   and look for code that would prevent the suspected failure. Keep a bounded record
   of the file ranges returned. These show what the model saw.
3. **Report.** Require the trigger and consequence. Anchor each `report` on an
   added line the reviewer actually read. Check the quote against captured bytes.
   For a claim about another file, let the reviewer cite a supporting path and line
   it read. Validate that reference and show it in the comment body. Keep the
   discussion on the changed line. A valid citation alone cannot prove a bug.
4. **Finish.** Reject a claim of completion while any admitted changed file is
   unread. Mark withheld changes and unfinished investigations as incomplete.
   Validate the report again before rendering. Recheck the PR head before publishing.

Start with literal search. The existing capture limit of 2,000 files per side bounds
the first version. Report oversized input explicitly. If repeated reviews miss
callers, inspect what the model searched for. Try symbol lookup on the same cases
before taking on a persistent index. If capture itself fails, address that separately.

## Stack

Keep the [review loop](../src/agents/diffuse/review.go), [tool session](../src/agents/share/tools/tools.go),
[capture](../src/engine/capture/source.go), [validation](../src/engine/report/validate.go)
and [publishing](github.md) in Go. Let GitHub Actions schedule the first reviews.

For OpenAI Responses, Go starts one embedded TypeScript worker on Bun per
review. The worker uses [Aro AI](https://github.com/arocomputer/ai) for streamed
provider turns and holds the transcript. It returns complete tool calls over
private stdio. Go executes them and decides when the review ends. See the
[stack decision](stack.md).

## Connections

The first integration uses the configured API key and model. Automatic
reviewer switching has been removed. The table describes the target design.
Direct ChatGPT sign-in and the restricted Claude Code tool bridge remain proposed.
Today's managed agents still use their native tools. Keep personal sign-ins out of CI.

| Choice | Who runs model turns | How the review tools work |
| --- | --- | --- |
| ChatGPT plan | Diffuse via OpenAI Responses | Local function calls |
| OpenAI API key | Diffuse via OpenAI Responses | Same functions |
| Anthropic API key | Diffuse via Anthropic Messages | Same functions |
| Claude subscription | Unmodified local Claude Code, subject to Anthropic's terms | Diffuse supplies only the four tools over a private stdio MCP connection |

**ChatGPT.** Use [OpenAI's open-source flow](https://developers.openai.com/siwc/token-sharing-open-source).
Register Diffuse, persist a per-host ID, use browser sign-in with PKCE and verify
identity and plan consent. Keep refresh and revocation in the local connection.
This changes today's promise that Diffuse never stores a subscription credential.
Isolate credentials from tools, logs, saved reviews, CI and the GitHub App. Never
import a Codex login. Use the account's model list and the public Responses endpoint.
The [preview requirements](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations)
include streaming, `store: false`, client-managed history and namespaced tools.
Enforce limits locally and dispatch only complete tool calls.

**Claude.** Leave sign-in and credentials with Claude Code. Confirm the
[conditions for running Claude Code in a product](https://code.claude.com/docs/en/legal-and-compliance)
before offering this path. Test the [CLI](https://code.claude.com/docs/en/cli-reference)
in the existing sandbox with an isolated working directory, built-in tools disabled,
hooks and repository configuration excluded and only Diffuse's MCP server connected.
The server gets the admitted snapshot and no credentials. Prove that a second
server, native read or shell cannot bypass the session. If that fails, keep direct
Anthropic API access available and leave the subscription path experimental.

## Build order

1. **Verify the connected loop.** The Bun worker and four Go tools pass scripted
   complete and interrupted reviews. Test the two PR cases above with the [evals](evals.md).
   Check the caller citation and the changed line against ranges actually read.
   Keep labels outside the review. Verify that a broken stream cannot finish cleanly.
2. **Prove delivery.** Use the existing `review --publish` on a trusted test PR.
   Opening a ready PR or leaving draft triggers one job. Verify one summary, one
   inline comment, no repeat on rerun and no stale publication after a push.
   The current CI template is untested. Publisher tests use a fake GitHub API.
3. **Expand connections.** Add Anthropic Messages in Bun and ChatGPT sign-in.
   Test interrupted streams and revoked access. Prove Claude Code can use the
   same tools over stdio and cannot declare success with a prose answer. Run the
   paired cases through each working connection.
4. **Retire the old paths.** Once replacements work, remove the managed Codex
   install and runner, free-form report parsing and redundant setup choices.
   Tell users with obsolete settings how to reconnect. Leave their existing
   sign-ins and history untouched. Compare repeated results against the original
   33 cases, tracking false positives, misses, incomplete runs, time and usage.

Pause the second review pass, provider catalog expansion, general shell, hosted App,
dashboard, feedback learning and multi-agent work. Reconsider each only when a
specific failed review or deployment shows why it is needed.
