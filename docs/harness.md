# A review harness for Diffuse

Diffuse runs one read-only review loop over a captured change. GitHub pull
requests and local reviews use the same tools and report contract. See
[how it works](how-it-works.md) for limits and [the roadmap](../ROADMAP.md)
for the remaining validation work.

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

Run one review by default. An optional verification session challenges new findings. Diffuse chooses the context, exposes
the tools, enforces the budget, records evidence and decides when the review is
complete. The model chooses which leads to investigate.

1. **Prepare.** Use the connection and model selected by the operator. Capture
   the PR head and its merge base, apply disclosure rules to both and bind the
   review to the full captured identity. Start with the diff, changed paths and base
   revision guidance. Treat source and prior comments as untrusted data.
2. **Investigate.** Give the model `diff`, `search` and `read` over the admitted snapshot.
   Follow a changed symbol to callers, tests or contracts. Compare the old behavior
   and look for code that would prevent the suspected failure. Keep a bounded record
   of the file ranges returned. These show what the model saw.
3. **Report.** Require the trigger and consequence. Anchor each `report` on an
   addition or removal the reviewer actually read. Check the quote against captured bytes.
   For a claim about another file, let the reviewer cite a supporting path and line
   it read. Validate that reference and show it in the comment body. Keep the
   discussion on the changed line. A valid citation alone cannot prove a bug.
4. **Recheck prior findings.** On a repeat PR review, inspect the current
   implementation and cite the code that still permits or now prevents each
   earlier failure. Leave uncertain issues unverified and finish partial.
5. **Finish.** Reject a claim of completion until every admitted addition and removal
   has been inspected. Mark withheld changes and unfinished investigations as incomplete.
   Validate the report again before rendering. Recheck the PR head before each write.

Use `diff` to inspect both sides together. Use `search` with context to see
a caller and its guard in one trip. Symbol search skips comments and strings in
Go and uses identifier boundaries elsewhere. Reference search follows direct
imports from a named Go or Python function and one local Go binding. Inspect
the actual call and any guard that handles the changed result.

## Stack

Keep the [review loop](../src/harness/review.go), [tool session](../src/harness/tools/tools.go),
[capture](../src/engine/capture/source.go), [validation](../src/engine/report/validate.go)
and [publishing](github.md) in Go. Let GitHub Actions schedule the first reviews.

For all three provider protocols, Go starts one embedded TypeScript worker on Bun per
review. The worker uses [Ai](https://github.com/arocomputer/ai) to stream
model replies and keeps the transcript. It returns complete tool calls over
private stdio. Go executes them and decides when the review ends. See the
[stack decision](stack.md).

## What a useful finding says

Give the trigger, consequence and relevant contract in a short comment. Include
a small correction when the right fix is clear. Report one finding per root
cause. Skip style preferences, low-impact cleanup and generic test requests.
Keep the summary about changed behavior, coverage and limits. A clean review
does not certify that a change is safe to merge.

## Connections

Configure one [model endpoint](configuration.md#provider-protocols) at a time.
The worker handles Responses, Chat Completions or Messages over streaming HTTP.
Each protocol gets five core tools plus `recheck` when earlier findings are present.
The operator can also enable [browser reproduction](browser.md). [ChatGPT sign-in](configuration.md#chatgpt-subscription)
runs separately from review. There is no external coding agent, executable
override or general shell.
