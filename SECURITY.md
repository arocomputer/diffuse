# Security

Report vulnerabilities privately to **security@intuitum.sh**, the existing
project security contact. Do not include credentials or proprietary source in
a public issue. Include the revision, deployment mode, affected boundary, and
minimal reproduction. V2 is not ready for production or untrusted reviews.

## Current implementation

Only CLI help/version and build infrastructure exist. The container is
non-root and the smoke check runs with a read-only filesystem, no network,
and dropped capabilities. This does **not** establish an agent sandbox or
prove review isolation. There are no mounted credentials or agent binaries.

## Requirements for the rewrite

- Treat diffs, repository files, configuration, webhooks, and agent output as
  untrusted. Never execute repository hooks, config plugins, or build scripts
  just to inspect source.
- Pin the revision being reviewed. Validate finding paths and lines against
  that revision before publication, and recheck supersession before writing.
- Authenticate webhooks, deduplicate events durably, bound resource use, and
  make retries safe at GitHub and database boundaries.
- Keep GitHub, database, and operator credentials out of agent execution.
  Place provider credentials only where execution needs them; never log them
  or include them in snapshots, prompts, or findings.
- Use actual OS/process isolation for external agents and verify it on each
  supported platform. Tool allowlists and container config are defense in
  depth, not evidence that the boundary works.
- Validate archive paths, member types, expansion sizes, and file counts;
  reject symlink/path traversal. Reconsider v1 transport limits instead of
  silently inheriting them as enterprise requirements.
- Do not promise that prompt delimiters prevent prompt injection or that a
  domain allowlist prevents data exfiltration to an allowed destination.

Licensing, release signing, operational auth, backup/recovery, agent execution,
and a review-quality evaluation corpus remain work to do, not shipped controls.
