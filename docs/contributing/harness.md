# A review harness for Diffuse

Diffuse runs one read-only review loop over a captured change. GitHub pull
requests and local reviews use the same tools and report contract. See
[the architecture](architecture.md) for limits and [development](development.md) for local checks.

## When to report a regression

Suppose a Go function now returns `nil` instead of an empty slice. To decide
whether that's a regression, check how the caller uses the result.

> **Empty searches now return `null`**
>
> When there are no matches, this branch returns a nil slice. The search handler in
> `handler.go` passes it straight to the JSON encoder, so clients receive `null`.
> The endpoint promises an array even when the result is empty.

Report the changed slice declaration after reading the handler and the contract.
If the handler already converts nil slices to empty arrays, the same change
preserves the contract and needs no finding.

## What Diffuse owns

Diffuse runs one review by default. An optional verification session checks
new findings. Diffuse chooses the context, provides the tools, enforces the
budget, records evidence and decides when the review is complete. The model
chooses what to investigate.

1. **Prepare.** Use the connection and model selected by the operator. Capture
   the PR head and its merge base, apply disclosure rules to both and bind the
   review to the full captured identity. Include a numbered first inspection
   alongside changed paths and base revision guidance. Treat source and prior
   comments as untrusted data.
2. **Investigate.** Give the model `diff`, `search` and `read` over the admitted snapshot.
   Start with a concrete input that might break a changed contract. Use Go
   hints to locate callers, tests and branches that treat inputs differently.
   Verify that a possible field match refers to the same data on both paths.
   Check the producer, guards and defaults before claiming an invalid value
   reaches a consumer. Compare the observable result with the old behavior.
   Skip claims that require guessing what withheld files do. Keep a bounded record
   of the file ranges returned. Count coverage only after the provider
   responds to the request containing those ranges.
3. **Report.** Require the trigger and consequence. Anchor each `report` on an
   addition or removal the reviewer read. Check the quote against captured bytes.
   For a claim about another file, let the reviewer cite a supporting path and line
   it read. Validate that reference and show it in the comment body. Keep the
   discussion on the changed line. A valid citation alone cannot prove a bug.
4. **Recheck prior findings.** On a repeat PR review, inspect the current
   implementation and cite the code that still permits or now prevents each
   earlier failure. Leave uncertain issues unverified and finish partial.
5. **Finish.** Reject a claim of completion until every admitted addition and removal
   has been inspected. Mark withheld changes and unfinished investigations as incomplete.
   Validate the report again before rendering. Recheck the PR head before each write.

Use `diff` with an empty path to batch unread changes across files. Use a
named path for patch context. Use `search` with context to see
a caller and its guard in one call. Symbol search skips comments and strings in
Go and uses identifier boundaries elsewhere. Reference search follows direct
imports from a named Go or Python function and one local Go binding. Inspect
the call and any guard that handles the changed result.

## Stack

Keep the [review loop](../../src/harness/review.go), [tool session](../../src/harness/tools/tools.go),
[capture](../../src/engine/capture/source.go), [validation](../../src/engine/report/validate.go)
and [publishing](github.md) in Go.

For all three provider protocols, one [conversation](../../src/harness/provider.go) per
review uses [Ai](https://github.com/arocomputer/ai)'s Go client to stream
model replies and keeps the transcript. It proposes complete tool calls. The
loop executes them and decides when the review ends.

## What a useful finding says

Give the trigger, consequence and relevant contract in a short comment. Include
a small correction when the right fix is clear. Report one finding per root
cause. Skip style preferences, low-impact cleanup and generic test requests.
Keep the summary about changed behavior, coverage and limits. A clean review
does not certify that a change is safe to merge.

## Connections

Configure one [model endpoint](architecture.md#provider-protocols) at a time.
Diffuse handles Responses, Chat Completions or Messages over streaming HTTP.
Each protocol gets five core tools plus `recheck` when earlier findings are present.
The operator can also enable [browser reproduction](../browser.md). [ChatGPT sign-in](../providers.md#chatgpt)
runs separately from review. [Claude](architecture.md#claude)
runs the operator's `claude` program with these tools and nothing else. There is no
executable override or general shell.
