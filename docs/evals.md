# Evaluating review quality

`diffuse eval` scores a profile against changes whose real defects you know, so a
prompt, model, agent or `--verify` setting is judged by numbers rather than by feel.
It is an explicit run: **every case's admitted source goes to the configured provider
or agent**. It is never part of `./x check`, which makes no provider calls.

## Cases

Cases live outside the repository (default `~/.diffuse/evals/`, or pass a directory).
Keep private source and answers there, not in a pull request.

```text
evals/
  off-by-one/
    case.json
    repo/            # a Git repository holding the change
  clean-refactor/
    case.json
    repo/
```

```json
{
  "base": "main",
  "working": false,
  "tolerance": 3,
  "expected": [{"path": "pager.go", "line": 42}]
}
```

`base` and `working` choose the change exactly as `review` does (committed work since
the merge-base by default). `expected` lists the true defects as head-side file and
line; a finding within `tolerance` lines (default 3) of an unclaimed one in the same
file counts as a match. A case with `"expected": []` is a clean change, where any
finding is noise. Include realistic clean changes: a reviewer that flags everything
scores perfect recall.

A case can instead ship `base/` and `head/` trees in place of `repo/`: Diffuse builds a
temporary Git repository (base committed, then head) and reviews `HEAD~1` against
`HEAD`, which is how the corpus can live inside this repository. Only regular files are
allowed. A defect must be an **added** line, because findings can only anchor to added
lines; a change that merely deletes a safeguard cannot be labelled.

## Shared corpus

[`evals/`](../evals/README.md) ships six small synthetic cases (four defects, two clean
changes) so anyone can run `diffuse eval ./evals` on a first baseline. A test checks every
label points at a real added line. It is a smoke test of the harness, not a benchmark,
and no results are committed because none exist yet against a live model.

## Running

```sh
diffuse eval                       # default profile, ~/.diffuse/evals
diffuse eval ./evals --profile claude --repeat 3
diffuse eval --verify --format json > baseline.json
```

`--repeat N` runs each case N times with the same input, because one run says little
about a nondeterministic reviewer. Each run reports its outcome (partial, failed or
cancelled runs are counted as incomplete, never as clean), findings, matched,
unmatched, missed, requests, tool calls, elapsed time and token usage when known.

The summary gives precision (matched findings over all findings) and recall (matched
over expected), each omitted when there is nothing to divide. Treat **unmatched** as
noise only if your labels are complete; an unlabelled real defect also lands there.
The summary also counts clean-case runs that reported any finding.

## Agreement check

`--verify` (or `verify = true` in a profile) re-reviews each finding's file in a
second, independent run and drops findings that run does not reproduce (within three
lines, same file). It is a self-consistency filter, not proof of correctness: a bug
both runs miss survives nothing, and a real defect one run misses is dropped. A
verifier that fails or is cancelled keeps the finding as unverified. Whether it
should be on by default is decided by `diffuse eval` results on your own cases.
