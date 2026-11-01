# Shared evaluation corpus

Small synthetic changes with known defects and known-clean changes, for scoring a
review profile with `diffuse eval ./evals` ([how it works](../docs/evals.md)).

Each case holds a `base/` tree, a `head/` tree and a `case.json` listing the true
defects (`expected`). A case with `"expected": []` is a clean change where any finding
is noise. The code is invented for this purpose; it contains no real project's source.

| Case | Kind | The defect |
| --- | --- | --- |
| `go-page-slice` | defect | Slicing past the end of the items on the last page |
| `py-sql-concat` | defect | A query built by string concatenation (SQL injection) |
| `go-unchecked-error` | defect | Read and parse errors ignored, returning a zero value as success |
| `go-map-race` | defect | A new method iterating a map without the lock every other method holds |
| `go-clean-rename` | clean | A parameter rename and a doc comment |
| `py-clean-helper` | clean | A new, correct helper |

A defect must be an added line, because findings can only anchor to added lines; a change that only deletes a safeguard cannot be labelled. Six cases are a smoke test of the harness and a first baseline, not a benchmark: one run
of a good reviewer can score perfectly, and a handful of cases cannot separate two good
reviewers. Grow it with realistic cases (and keep private source out of the repository;
put those in `~/.diffuse/evals`). No results are committed here because none have been
produced against a live model.
