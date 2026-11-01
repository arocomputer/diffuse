# Evaluating review quality

`./x evals` scores the configured reviewer against changes whose real defects you know, so a prompt,
model or agent is judged by numbers rather than by feel. It is development tooling in
`scripts/evals`, not part of the `diffuse` binary or a user command. It is an explicit
run: **every case's admitted source goes to the configured provider or agent**. It is
never part of `./x check`, which makes no provider calls.

## Cases

The shared corpus is [`evals/`](../evals/README.md): six small synthetic cases (four
defects, two clean changes). Pass another directory to use private cases; keep private
source and answers out of the repository.

```text
evals/
  off-by-one/
    case.json
    base/            # files before the change
    head/            # files after
```

```json
{
  "tolerance": 3,
  "expected": [{"path": "pager.go", "line": 42}]
}
```

A case ships `base/` and `head/` trees (Diffuse builds a temporary Git repository,
base committed then head, and reviews `HEAD~1` against `HEAD`) or a `repo/` directory
holding a Git repository, with optional `"base"` and `"working"` choosing the change
as `review` does. Only regular files are allowed in trees. `expected` lists true
defects as head-side file and line; a finding within `tolerance` lines (default 3) of
an unclaimed one in the same file is a match. A case with `"expected": []` is a clean
change where any finding is noise: include realistic clean changes, or a reviewer that
flags everything scores perfect recall. A defect must be an **added** line, because
findings can only anchor to added lines; a change that merely deletes a safeguard
cannot be labelled. A test checks every shipped label points at a real added line.

## Running

```sh
./x evals                              # the configured reviewer, ./evals
./x evals -repeat 3 ./evals
./x evals -format json > baseline.json
```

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
dropped. It lives here, not in `diffuse review`, until these numbers show it helps; run
with and without it on the same cases and compare precision and recall.

Six cases are a smoke test of the harness, not a benchmark. No results are committed
because none exist yet against a live model.
