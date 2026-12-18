# Roadmap

## Scope

Diffuse is a read-only [review harness](docs/harness.md) for GitHub pull
requests and local Git changes. Its job is to find regressions, show the
evidence and explain the impact. Go owns the investigation. A TypeScript
worker on Bun connects directly to one model provider per review.

## Implemented

- Capture the exact change and surrounding source. Filter both revisions,
  show exclusions, and take repository guidance from the base revision.
- Stream Responses, Chat Completions and Messages. Bound requests, time and
  tool calls. Keep recent source results in context and let the reviewer
  retrieve older ones.
- Search with context by literal, regular expression or identifier. Follow Go
  and Python references, Go methods and thin wrappers, and named TypeScript
  imports. Inspect calls through local Go bindings. Page through numbered patches.
  Require evidence for both additions and removals and check supporting
  caller citations on head. Track partial coverage separately.
- Apply base revision guidance to the repository and affected directories.
  Use personal rules and explicit local feedback for matching files.
- Reassess earlier local findings and optionally verify new findings against
  the same snapshot. Score citations, severity and consistency separately.
- Let the reviewer [drive a test site](docs/browser.md) when enabled, then
  attach a recording link to a source-backed finding.
- Save validated reviews locally and reopen them as text, Markdown or JSON.
  Publish a titled summary with source links, severity-ranked inline findings
  and a check in [CI](docs/github.md). Check the current head before
  each write and deduplicate comments from the configured bot. Recheck prior
  findings against current head evidence and surface unresolved ones.

## What remains before release

1. **Measure repeatability.** Compare future changes with the first
   [live evaluation](docs/evals.md). Repeat all cases with the updated
   completion limit and track
   changes in missed issues, incorrect citations, noise, incomplete runs,
   elapsed time and usage. Inspect the explanations before changing a label.
2. **Prove delivery.** Use a trusted test PR to verify the workflow on open
   and on leaving draft. Check the summary, inline anchor and check run.
   Rerun without duplicating the finding. Push during review and confirm that
   publication stops when the head changes. The [live recheck exercise](docs/github.md#local-workflow-exercise)
   used a local GitHub API stand-in.
3. **Follow failures.** Add multi-file regression cases from real misses.
   Check whether the severity fits the trigger and impact. The first run
   marked 18 of 23 findings P0. Repeat the corpus with the revised severity
   guidance. Track missed indirect calls, alternative
   anchors and ambiguous bindings against both defective and safe cases.
4. **Verify release identity.** Resolve the remaining [release requirements](docs/development.md#releasing)
   before publishing. V2 is unreleased.
