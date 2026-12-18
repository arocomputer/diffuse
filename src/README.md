# Source map

The root `main.go` delegates to `cli`. Follow a review from
[the command](cli/review/review.go) to [preparation](engine/prepare.go),
[the loop](harness/review.go) and [validation](engine/report/validate.go).

| Package | Responsibility |
| --- | --- |
| `cli` | Dispatch commands and report exit status |
| `cli/review` | Capture options, preview, saved reviews, rendering and publication |
| `cli/manage`, `cli/complete`, `cli/term` | Reviewer settings, provider verification, doctor, local installation, completions and terminal output |
| `harness` | Configure one provider, assemble the brief, run bounded turns and dispatch complete batches |
| `harness/tools` | Read, search and diff frozen source, check evidence, record findings and measure coverage |
| `engine` | Prepare the change, validate the result and derive the view for renderers |
| `engine/capture` | Git, frozen source, diffs, guidance and disclosure filtering |
| `engine/report` | Pure change identity, finding, fingerprint and report contracts |
| `store/config`, `store/home`, `store/reviews` | Operator settings, model catalog cache, saved provider keys, private file writes and local history |
| `publish/github` | GitHub API, duplicate suppression, summaries, inline comments and checks |

## Boundaries

[The import check](../scripts/check/main.go) enforces the allowed dependencies.
The engine never imports the harness, CLI, storage or publisher. Capture may
import the report contract. Review tools depend only on capture and report.
The provider worker owns the transcript. It cannot dispatch a tool or mark a
review complete. Publishing consumes validated results and the GitHub token
stays out of the worker.

## Editing the harness

- Change judgment in [brief.md](harness/brief.md) and first-turn data in
  [brief.go](harness/brief.go).
- Change provider configuration in [client.go](harness/client.go), presets
  in [the generator](../scripts/providers/main.go) and stream handling in
  [worker.ts](harness/worker.ts). Rebuild the embedded JS with `./x worker`.
- Register tools in [tools.go](harness/tools/tools.go). Search windows and patch
  numbering live in [search.go](engine/capture/search.go) and [diff.go](engine/capture/diff.go).
  Follow function references in [references.go](engine/capture/references.go).
  Reassess earlier PR findings in [recheck.go](harness/tools/recheck.go).
  Track returned ranges in [coverage.go](harness/tools/coverage.go) and citation
  checks in [finding.go](harness/tools/finding.go). Keep final report
  validation independent of the model protocol.
- Keep code in its owning package with focused matching `_test.go` files.
  See [development](../docs/development.md) for checks.
