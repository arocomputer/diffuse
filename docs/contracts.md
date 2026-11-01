# Capture and report contracts

These are the current internal Go contracts, not a versioned SDK or a public
remote API. Their definitions in `src/core/report.go` are authoritative. Use
`go doc ./src/core` to inspect them; don't import agent/vendor types into core.

## Input and ownership

`workspace.Capture` returns a `Snapshot`:

| Field | Meaning |
| --- | --- |
| `Request` | Exact identity, changed-file set and commentable head-side lines |
| `Files` | Captured selected-source bytes/modes (working tree or committed HEAD) |
| `BaseFiles` | Captured base bytes/modes, including deleted source context |

The manifest encodes only `Request`; full source maps are omitted from JSON.
The request still quotes added source lines and is not safe to share blindly.
The maps own byte copies rather than live file paths, but are mutable Go data:
trusted callers must treat them as read-only. Shared engine preparation clones
admitted bytes into private in-memory ownership; there is no signed archive,
workspace artifact or durable transport yet.

## Change identity

`ChangeIdentity` contains `BaseSHA`, `HeadSHA`, `WorkspaceDigest`, `DiffDigest`
and `ContextDigest`.
Git IDs are canonical full-length SHA-1 or SHA-256 strings. All content digests
are canonical lowercase SHA-256 strings. The workspace digest frames sorted
paths, modes and bytes. The change digest hashes canonical captured change data,
including base/workspace identities; it is not a hash of display patch text.

`ContextDigest` binds both admitted source trees, disclosure policy and exclusions.
Raw capture binds its unfiltered trees with no policy. Preparation retains the
original workspace/change digests but replaces the context digest. See
[preparation](preparation.md).

HEAD alone cannot identify dirty local changes. All five identity fields must
match between request and report. Hash matching binds data; it is not a
signature, an authorization grant, proof of correctness or evidence of isolation.

`ReviewRequest.ChangedFiles` includes deletion-only and binary changes.
`Lines` contains added/head-side locations and their exact text, without the LF
separator. CR bytes in CRLF text are retained by the current diff parser.
Deleted-side anchors, context-only anchors and multi-line finding evidence are
not supported in this first contract.
`ExcludedFiles` identifies withheld changed files. They remain in `ChangedFiles`,
have no quoted anchors and cannot appear in declared coverage. Consequently any
changed-file exclusion prevents a completed review; partial results need a reason.

## Candidate findings

Every `Finding` has path, one-based line, title, failure explanation (`Body`),
and a verbatim anchor-line quote (`Evidence`). `ValidateReport` requires:

- Exact captured identity and canonical input paths/locations.
- Unique changed files, changed-line locations and declared reviewed files.
- Only files from the changed set in declared coverage.
- Every finding anchored to a declared-reviewed added line.
- A nonblank title, body and evidence quote matching that line exactly.

An invalid report fails as a whole. Findings are not silently discarded to
produce an apparently clean report. Exact duplicate findings are rejected;
semantic duplicates are not yet reconciled. Defect validity cannot be
established by these checks.

## Outcomes and coverage

| Outcome | Validation |
| --- | --- |
| `completed` | Every changed file appears in declared coverage; zero findings is allowed |
| `partial` | Nonblank reason required; findings in declared-covered locations are allowed |
| `failed` | Nonblank reason required; no publishable findings |
| `cancelled` | Nonblank reason required; no publishable findings |

Unknown/missing outcomes fail. A partial result must not be presented as a clean
completed review. Declared file coverage is not independent evidence that an
agent inspected or understood a file. `review --publish` posts reports, and any consumer
must preserve outcome/reason rather than interpret any empty finding list as
success. `running` will belong to execution lifecycle, not completed report data.

## Validation boundaries

This validator assumes its request came from a trusted capture path. Untrusted
future network input will need bounded decoding, authentication, resource limits
and identity verification before reaching it. Core currently does not impose
transport/result size budgets, redact secrets, reconcile semantic duplicates, execute a
verifier, assign risk/confidence scores or create GitHub payloads.
The API runner separately bounds received JSON and work, rejects ambiguous JSON
keys/unknown report fields and returns a failed report instead of raw model data
on validation failure. See [review](review.md).
