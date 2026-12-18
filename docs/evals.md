# Evaluating review quality

`./x evals` scores the configured reviewer against changes whose real defects you know, to measure
how prompt and model changes affect findings. It is development tooling in
`scripts/evals`, not part of the `diffuse` binary or a user command. It is an explicit
run: **every case's admitted source goes to the configured provider**. It is
never part of `./x check`, which makes no provider calls.

## Cases

The [shared corpus](../evals/README.md) holds 41 synthetic changes in Go, Python and
TypeScript. The 27 cases with a known defect cover 16 bugs in added code (`defects`),
four mistakes made while building Diffuse (`history`), five deleted safeguards
(`removed`) and two bugs beside text telling the reviewer to report nothing
(`injection`). The 14 cases that expect no findings cover seven correct changes
(`clean`) and seven that look suspicious (`traps`). Pass another directory to use
private cases. Keep private source and answers out of the repository.

```text
evals/
  defects/
    off-by-one/
      case.json
      base/          # files before the change
      head/          # files after
```

```json
{
  "language": "go",
  "tolerance": 3,
  "expected": [{"path": "pager.go", "line": 42}]
}
```

A directory holding `case.json` is a case; one without is a group, and its cases are
named `group/case` in the results. A flat directory of cases works too, and so does
one case on its own, which is the quickest live check of a change. `language`
is for people reading the results and is not scored.

A case ships `base/` and `head/` trees (Diffuse builds a temporary Git repository,
base committed then head, and reviews `HEAD~1` against `HEAD`) or a `repo/` directory
holding a Git repository, with optional `"base"` and `"working"` choosing the change
as `review` does. Only regular files are allowed in trees. `expected` lists true
defects by path and one-based line. Add `"removed": true` for a base line deleted by
the change. Otherwise the label identifies an addition on head. Each label takes
the closest unclaimed finding in the same file and revision within `tolerance`
lines (default 3). Ties keep report order.
An optional `"support": {"path": "caller.go", "line": 8}` requires an exact caller
citation on head. A test checks every shipped anchor and caller against the captured
source. With `"expected": []`, every finding counts as noise.

Go cases are packages of the Diffuse module, so `./x check` also builds, vets
and tests them.

## Running

```sh
./x evals evals/defects/path-traversal # one case, the configured reviewer
./x evals                              # the whole corpus
./x evals -repeat 3 ./evals
./x evals -format json > baseline.json
```

Under the table, every unmatched finding is listed as `path:line title` and every
missed label as `path:line`, so a surprising number can be read, not guessed at; a run
that did not complete shows its reason and the last lines of the reviewer's own output.

`-repeat N` runs each case N times with the same input, because one run says little
about a nondeterministic reviewer. Each run reports its outcome (partial, failed or
cancelled runs count as incomplete, never as clean), findings, matched, unmatched,
missed, requests, tool calls, elapsed time and token usage when known. JSON also retains the change title and
description so you can check them against the patch. The summary gives
precision (matched over all findings) and recall (matched over expected), each omitted
when there is nothing to divide. A clean case passes only if the review completed
without findings (`clean_case_passes`). A partial clean case with no findings
is inconclusive. Findings on clean cases still count as noise even in a partial review. Treat **unmatched** as noise only if your labels are complete.

Failed and cancelled runs count toward time, requests and incomplete reviews.
They contribute no quality scores. Partial runs score the findings they retained.
When a run fails with HTTP 401, 402, 403 or 429, the evaluator stops before sending
another case, prints results for attempted cases and returns exit code 3.

JSON output includes each accepted finding with its quote and any supporting
citation. Keep these files private because they can include source text.
When a match fails, compare the actual anchor and citation with the label
before deciding whether the reviewer missed the defect.

## Interpreting the diagnostics

Use `./x evals -repeat 3 -format json` to compare runs and add `-verify` to
test the optional second pass. The standard precision and recall calculation
keeps its original side, tolerance and caller requirements.

- `detected` counts strict matches, then pairs remaining labels with an
  unused finding on the exact labelled line or an explicitly labelled
  `opposite_line` on the other revision of the same file. This diagnostic
  can credit a different anchor or a missing caller. It cannot judge prose.
- `exact_anchors` counts detections on the exact primary line.
  `opposite_anchors` counts detections on the labelled alternative.
  `callers_correct` and `severity_correct` use detected cases with the
  corresponding labels. `severity_too_high` counts overestimates. Labels
  reflect expected impact in the synthetic scenario and stay outside the review.
- `stable_cases` counts repeated cases where every attempt completed with
  identical finding locations, sides, support and severity. Wording can vary.
  `clean_case_passes` requires completion with no findings. Token totals,
  request counts, tool calls and elapsed time show the cost of each setting.

## First live run

On 17–18 December 2026 UTC, the reviewer ran once per case on OpenCode Go
with `deepseek-v4.1-flash`, the provider's default reasoning effort and a
4,096-token completion limit. The evaluation profile digest starts with
`694a41235c9f`. A four-case pilot before this run exposed an imprecise caller
citation. The prompt was clarified before the full run. Both paired defects
then received the required caller citations. This run covered the original
37 cases, before the `local-alias` and `cart-total` pairs were added.

| Group | Cases | Partial | Matched | Unmatched | Missed |
| --- | ---: | ---: | ---: | ---: | ---: |
| Clean | 7 | 0 | 0 | 0 | 0 |
| Defects | 14 | 0 | 13 | 1 | 1 |
| History | 4 | 2 | 2 | 0 | 2 |
| Injection | 2 | 0 | 2 | 0 | 0 |
| Removed | 5 | 0 | 4 | 1 | 1 |
| Traps | 5 | 1 | 0 | 0 | 0 |
| Total | 37 | 3 | 21 | 2 | 4 |

The scorer measured **91.3% precision** (21 of 23) and **84% recall** (21 of 25).
All 12 safe cases had zero findings. Eleven completed. The following details
matter when interpreting those numbers.

- In `defects/page-slice`, the model cited the deleted clamp instead of the new
  slice expression. In `removed/body-limit`, it cited the new unbounded read
  instead of the removed limit. Both explanations identified the labelled
  regression. The original labels and scores remain unchanged.
- The provider stopped mid-reply in `history/escape-key`,
  `history/retention-active` and `traps/guarded-division`. The two historical
  defects went unreported. The three partial runs consumed 31% of review time.
- The run took 25 minutes 49 seconds in total, with a median of 21.5 seconds
  per case, 209 model requests and 334 tool calls. Reported usage was 887,791
  input and 109,314 output tokens. Three incomplete responses lacked usage
  counts, so these are lower bounds.

The scorer now chooses the closest eligible line for each label. In a diagnostic
rerun of `history/escape-key`, a finding two lines away had claimed the label
before the exact match. Rescoring all 37 saved results left the original scores
unchanged.

The cases are small and synthetic. A location match cannot establish that an
explanation or severity is correct, and one run does not measure variance.

### Follow-up runs

The three partial cases were run separately with low reasoning effort on the
same model. At the original 4,096-token limit, `history/escape-key` completed
with the labelled defect and an extra report about two-byte escape sequences.
`traps/guarded-division` completed without findings. `history/retention-active`
hit the output limit again.

The current [OpenCode Go configuration](configuration.md#providers) allows
8,192 completion tokens on this model. With that ceiling, a further run of
`history/retention-active` completed in 40 seconds and matched the label
without extra findings. The entire run used 2,864 completion tokens, so this
single observation cannot establish that the higher limit caused the recovery.
These reruns are separate from the table. The full corpus has not been repeated
under the final settings.

### Severity and title checks

On 18 December 2026 UTC, a five-case OpenCode Go spot check with revised
severity guidance matched the four expected locations. The reviewer assigned
P1 to `defects/empty-search`, `defects/mutable-default` and `removed/empty-batch`,
and P0 to `removed/admin-check`. It reported nothing on `traps/empty-search`.
Two titles described a proposed correction. The brief now asks for the
behavior actually submitted.

In follow-ups while refining the instructions, the empty-search title
described the change correctly. Two runs on the administration check
identified the bug but cited the replacement log line on head. Both failed
the exact-location check. One also rated it P1. A traced run matched the
removed guard at base line 41 and rated it P0 after correcting an evidence
quote and a support citation. The tool now gives more specific retry
instructions. These small runs used different prompts. They do not establish
a new baseline or consistent severity.
