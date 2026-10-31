# Engine

Review planning, agent adapters, verification, and work budgets belong here.
Agent execution is a mechanism, not a model/provider identity: record both
separately. A user may bring an agent, supported subscription, API key, or local
model; do not require two vendors or a connection to an Aro service.

Keep external agent processes behind an execution boundary. An agent proposes
findings; deterministic validation and publication remain Diffuse's job.
`Prepare` now captures local input, applies operator disclosure policy and owns
a private base/head workspace. `Request` and `Exclusions` return defensive copies;
`Validate` checks artifact integrity and then core report semantics. Call `Close`
after use. `Prepared.Review` invokes the API runner over cloned admitted source;
the package-level `Review` also owns preparation and cleanup. Tampered artifacts
are rejected before disclosure and before result acceptance. Optional durable
orchestration lives in `server`/`store`, without making database-free review depend
on either. No GitHub workflow or external-agent process adapter is implemented yet.
See [preparation contracts](../../docs/preparation.md).
