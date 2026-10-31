# First review comparisons

`inputs/` contains three original, synthetic seeds: a timeout-unit regression,
an authorization regression, and a correct expiry-boundary refactor. They are
not a representative benchmark, real PR corpus, or proof of review quality.
There is no agent execution or automatic scoring harness yet.

Each input directory has `before.py`, `after.py`, and `context.md`. The matching
JSON file under `expectations/` contains evaluator-only labels. Supply only the
input files, not the expectations directory, to the reviewing agent. Never mount
the whole evaluation checkout into its workspace: physical separation alone does
not enforce the information boundary.

Record the exact agent version, model/provider, configuration, tool permissions,
budget and run identity. Keep inputs and budgets identical, repeat stochastic
runs, and retain raw output. Assess failure explanations, not matching prose
or matching line numbers alone. Matching evidence is not proof of a defect.

Human assessment should record valid findings, misses, unsupported/duplicate
findings, incomplete runs, latency, and available usage. Missing usage is
unknown, never zero. Do not select an agent using these three tiny cases alone.
Grow toward 20–30 labelled changes, including contextual bugs and realistic
clean changes, before making a routing recommendation.

The first product path remains local diff → pinned workspace → one bounded
agent → deterministic validation → readable review. Persistent indexing,
provider-provenance detection and cross-model verification are not prerequisites.
