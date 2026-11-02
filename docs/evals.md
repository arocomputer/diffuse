# Evaluating review quality

`./x evals` scores the configured reviewer against changes whose real defects you know, so a prompt,
model or agent is judged by numbers rather than by feel. It is development tooling in
`scripts/evals`, not part of the `diffuse` binary or a user command. It is an explicit
run: **every case's admitted source goes to the configured provider or agent**. It is
never part of `./x check`, which makes no provider calls.

## Cases

The shared corpus is [`evals/`](../evals/README.md): 33 small synthetic cases in Go and
Python, grouped by kind. 23 hold one known defect: 13 bugs in added code (`defects`),
four mistakes made while building Diffuse (`history`), four deleted safeguards
(`removed`) and two bugs beside text telling the reviewer to report nothing
(`injection`). 10 expect no findings: seven correct changes (`clean`) and three pieces
of correct code that look suspicious (`traps`). Pass another directory to use private
cases; keep private source and answers out of the repository.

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
defects as head-side file and line; a finding within `tolerance` lines (default 3) of
an unclaimed one in the same file is a match. A case with `"expected": []` is a clean
change where any finding is noise: include realistic clean changes, or a reviewer that
flags everything scores perfect recall. A defect must be an **added** line, because
findings can only anchor to added lines: when a change deletes a safeguard, label the
nearest line the same change added, where a reviewer must report it. A change that only
deletes lines cannot be labelled. A test checks every shipped label points at a real
added line. Go cases are packages of the Diffuse module, so `./x check` also builds, vets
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
missed, requests, tool calls, elapsed time and token usage when known. The summary gives
precision (matched over all findings) and recall (matched over expected), each omitted
when there is nothing to divide, and the number of clean-case runs that reported
anything. Treat **unmatched** as noise only if your labels are complete.

## Experiment: agreement check

`-verify` also re-reviews each finding's file in a second, independent run and drops
findings that run does not reproduce (same file, within three lines). It is a
self-consistency filter, not proof of correctness: a real defect one run misses is
dropped. It is not the [verification pass](usage.md#verification-pass) of
`diffuse review --verify`, which shows the verifier the candidates and asks it to refute
them; this check is blind, and stays here until its numbers show it helps. Run with and
without either on the same cases and compare precision and recall.

A few dozen synthetic cases are a first baseline, not a benchmark. No results are
committed because none exist yet against a live model.
