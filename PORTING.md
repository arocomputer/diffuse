# V1 preservation and porting map

V1 is preserved as a file snapshot on the fresh repository's `v1` branch.
Its source was the old repository at commit
`42f7d5718ff93c9747edcceec89d781d8a0c1c86`. That old commit and its history
remain in the separate local backups, not in this repository's ancestry.
Files below refer to the `v1` snapshot, not to implemented v2 modules.

Preservation does not require copying Python into the new tree. Keep the
reference snapshot and read individual files with `git show v1:<path>`.
Before copying or translating code, resolve v1's BSL reuse rights and choose
v2's license. The new infrastructure contains no imported Python modules.

## Preserve behavior, re-evaluate mechanisms

| Area | V1 reference (paths under `packages/server/src/diffuse/` unless noted) | V2 treatment |
| --- | --- | --- |
| Repository safety | `repository/mirror.py`, `repository/scm.py` | Preserve exact-revision handling, sanitized Git environment, safe paths, locking and bounded fetch/checkout. Decouple token lookup from repository operations. |
| Parsing and graph | `repository/indexing/{chunker,graph,graph_models,tree_sitter_graph,file_index,index_version}.py` | Use language examples and expected symbols/edges as specifications. Validate Go grammar bindings and native packaging before promising portability. Python parsing also uses its AST; not everything is tree-sitter. |
| Index publication | `repository/indexing/{index_repo,store}.py` | Preserve atomic snapshot visibility and version identity. Rewrite SQL and I/O; do not carry the old schema. |
| Context retrieval | `repository/retrieval/{retrieve,context_models}.py`, `repository/query.py` | Preserve bounded, source-linked context and snapshot provenance. V1 uses graph + lexical ranking, not an active vector service. Compare against a simpler file-search baseline before making indexing mandatory. |
| Review policy | `repository/policy/{discovery,models,resolve,store}.py` | Preserve explicit configuration and safe guidance handling. Reconsider cascading layers and presentation settings; do not port the entire policy surface by default. |
| Findings | `review/diff.py`, `review/report_assembly.py`, `review/lineage.py` | Preserve exact-line validation, useful evidence, deduplication, continuity. Scores, diagrams and fingerprint formulas are not immutable product requirements. |
| GitHub lifecycle | `github/{api,app,review_publish,check,threads}.py`, `review/{failure_notice,interaction,trigger}.py` | Preserve HMAC validation, installation-token refresh, supersession, retry-safe publication, checks, visible failures and authorized reruns. Rewrite framework and persistence coupling. |
| Durable work | `review/workflow.py`, `worker.py`, `database/{review_store,check,finding,agent_investigation}.py` | Extract state transitions, leases, retries, stranded-check recovery and failure cases. New smaller implementation and schema; not a mechanical port. |
| Agent execution | `packages/host/src/diffuse_host/{investigation,runtime,sandbox,environment,claude,codex,errors,replay}.py` | Preserve bounded execution, cancellation, credential isolation and structured output checks. Revalidate every vendor flag/version claim. Remove the forced two-vendor model. |
| Workspace and grants | `packages/protocol/src/diffuse_protocol/{artifact,dispatch,access,result,review,prompt,secret,transport}.py` | Preserve archive validation, identity binding, expiration, result binding and usage semantics where a remote boundary needs them. Do not assume signed, twice-base64 in-envelope source delivery is the best v2 transport. |
| Optional relay | `packages/relay/`, `github/delivery_poller.py` | Keep as reference for outbound-only deployments, not as a required Aro-hosted dependency. Direct GitHub App operation must be independently usable. |
| Later features | `repository/{cross_repository,learning_models}.py`, `github/{conversation,feedback}.py`, `review/provenance.py` | Defer until the review loop has measured value. No inferred author-family routing or cross-repository access by default. |

## Test material worth saving

V1 has unit and PostgreSQL integration tests, not a representative model-quality
corpus. Most source snippets and provider responses are inline in Python tests;
there is no standalone fixture directory to copy.

Port focused cases **with the feature they protect**, not all tests up front:

- `packages/server/tests/test_{chunker,file_index,graph,multilanguage_graph,index_repo,retriever}.py`:
  parser examples, graph edges, ranking and context bounds.
- `test_{repository_policy,scm,repositories,repository_sync_all}.py`: safe
  paths, explicit configuration, immutable repository identity and guidance.
- `test_{diff_parser,report_assembly,finding_lineage}.py`: report validity and
  finding continuity.
- `test_{github,github_app,github_webhook_auth,github_review,github_check,github_threads}.py`:
  GitHub payload shapes, duplicate prevention, authorization and retry failures.
- `test_{check_completion_retry,stranded_check_external_id,trigger_skip_status_check,update_debounce}.py`:
  operational regressions that a happy-path demo will miss.
- `packages/host/tests/` and `packages/protocol/tests/`: hostile archives,
  capability/result binding, process failure, budget accounting and isolation.
- `tests/integration/`: SQL uniqueness, leases, transactions, migrations and
  check-claim recovery. Translate requirements, not table names.

Tests for obsolete runtime names, removed APIs, or forced vendor pairs are not
v2 requirements. Archive safety, authentication and revision integrity are.

## Differential checks

When a port is ready, run both implementations on the **same non-sensitive,
pinned source examples**. Compare files, chunks, symbols/edges, retrieved
locations and publication payloads. Record intentional changes rather than
assuming v1 is the oracle. Do not compare nondeterministic model prose byte
for byte. Evaluate reviewer quality separately with human-labelled changes.

V1's container, PostgreSQL and deployment checks passed during the branch
automation migration; that does not validate any new v2 port. V1 still needs
its original dependencies (including pgvector for the frozen initial schema).
Do not point it at a v2 database, invoke production agents, or assume old images
and external integrations remain compatible without verification.

## Infrastructure decisions

- Keep the `./x` convention, SHA-pinned Actions, native architecture testing,
  secret scanning, narrow CI permissions and non-root runtime.
- Replace PyInstaller and the three vendor-specific runtime images. Do not
  bundle every agent into the server image.
- Use plain PostgreSQL 17 for development, not pgvector retained solely for a
  legacy migration. V2 now uses original PostgreSQL jobs/scopes and fenced leases.
- Keep migration integrity and disposable integration databases when stores
  evolve; do not copy 23 historical migrations or add a no-op baseline.
- Do not copy the mandatory relay, ten-service topology, static-binary claim,
  old registry names, automated PR-writing workflow or release pipeline.
- Preserve v1 brand assets in `assets/` as reference; import them only when
  needed and after rights are settled. A CLI scaffold does not need them.
- Keep release signing, provenance, SBOMs, multi-architecture artifacts and
  durable distribution as release requirements. Publishing is deferred until
  license and release policy are decided, not silently carried over.

## Next implementation slice

1. Resolve licensing/rights. Exercise Go parsing and Git dependencies on native
   Linux amd64 and arm64 before committing to packaging promises.
2. Define revision/diff/finding contracts and validate real diff examples.
3. Prove one bounded, read-only agent investigation against a pinned workspace,
   including evidence validation and cancellation. No provider calls in CI.
4. Add direct GitHub App ingestion and retry-safe review/check publication,
   with a small durable store and real disposable-database tests.
5. Measure useful findings, misses, noise, latency and resource use. Add graph
   retrieval, richer policy and independent verification based on evidence.

The foundation does not mark any of these ports complete.

## API investigation provenance

The v2 API loop is an original implementation of the public Chat Completions
protocol, not a translation of v1's licensed process adapters. V1 failure categories
in this map informed checks for cancellation, bounded consumption, malformed
results and full result/input binding. Intentional differences: no forced vendor
pair, separate verifier, external process, shell, repository-configured tools or
live-checkout access. The first tool baseline is captured read/literal search.
Offline fake-transport tests do not constitute a live differential comparison,
subscription compatibility test or model-quality evaluation.

The original v2 durable store addresses duplicate delivery, stale completion,
lease loss, process interruption and cancellation categories in the v1 map.
Its schema and worker are not translated from v1. Deliberate differences: no
frozen schema, separate broker or implied exactly-once provider/publication
guarantee. A lease retry is a new attempt, never advertised as resumed reasoning.
