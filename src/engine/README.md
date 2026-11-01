# Engine

Review planning, agent adapters, verification, and work budgets belong here.
Agent execution is a mechanism, not a model/provider identity: record both
separately. A user may bring an agent, supported subscription, API key, or local
model; do not require two vendors or a connection to an Aro service.

Keep external agent processes behind an execution boundary. An agent proposes
findings; deterministic validation and publication remain Diffuse's job.
`Prepare` now captures local input, applies operator disclosure policy and holds
the admitted base/head source in memory. `Request` and `Exclusions` return
defensive copies; `Validate` checks core report semantics. `Prepared.Review`
invokes an `Investigator` (an API runner or an agent) over cloned admitted source; the package-level `Review`
also performs preparation. Optional durable
orchestration lives in `worker`/`store`, without making database-free review depend
on either. `diffuse review --publish` posts results from `src/github`; there is no server yet.
See [preparation contracts](../../docs/preparation.md).
