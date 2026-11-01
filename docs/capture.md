# Local change capture

Capture is the first step of every review: it pins exactly which bytes of which files
are being reviewed. `diffuse review --dry-run` runs only this step and prints the result,
so you can see what a review would send, and to whom, before anything is sent. It
invokes no agent, fetches no remote, calls no model and publishes nothing.

```sh
./x build
./bin/diffuse review --dry-run --working --base HEAD
./bin/diffuse review --dry-run --working --include-untracked
./bin/diffuse review --dry-run --base origin/main --format json
```

`--working` reviews uncommitted work against an exact base (default HEAD); without it the
committed branch work since the merge-base is reviewed.

Use a locally available base appropriate for your checkout; `origin/v2` is this
repository's development base, not a required branch name in reviewed projects.
In working-tree mode, the base is resolved locally as an exact commit with no
merge-base inference. The default HEAD comparison includes staged/unstaged tracked
work; specifying another revision includes committed differences as well.
Non-ignored untracked files require the explicit flag; ignored files stay out.
Renames are represented as removal/addition, not inferred identities.

## Committed branch input

Committed review (the default, without `--working`) captures the entire HEAD context directly from committed blobs,
not the index or live source. Staged, unstaged and untracked edits cannot leak
into either changed files or surrounding context. It cannot be combined with
`--include-untracked` (which requires `--working`).

The comparison begins at the unique merge-base of HEAD and the selected base,
so unrelated updates to the base branch are not attributed to this branch.
Unrelated histories or multiple merge bases fail explicitly. With no `--base`,
exactly one locally recorded symbolic remote HEAD must exist; absent/ambiguous
metadata requires an explicit base. No server, origin remote or network fetch
is required when a base is supplied. No branch names are guessed.

`Identity.BaseSHA` is the actual merge-base in this mode, not the selected base
branch tip. A moved HEAD observed before capture completes still fails the run.
Committed capture does not require a clean index or worktree. Unsupported modes
in the committed trees (such as submodules/symlinks) still fail.

## Captured identity

The manifest contains base/head Git IDs, a SHA-256 digest of captured workspace
paths/modes/bytes, and a SHA-256 digest of canonical captured change data. This
last digest is not the hash of a human-readable Git patch. Source changes with
the same HEAD produce different identities. Reports must match the full identity.

The library retains owned in-memory source copies for both base and workspace,
including deleted source context. Subsequent working-directory
edits do not change those copies. Capturing is not an atomic filesystem
transaction: observed per-file changes and HEAD/index movement fail capture,
but this is not a guarantee of a single point-in-time view under concurrent
writers. Stop editors/formatters from writing during capture when consistency
across related files matters.

The CLI prints a manifest and releases the source copies on exit. A durable,
read-only workspace artifact for an agent is still future work. In-process
consumers must treat the returned source copies as read-only.

## Safety and current constraints

- The reference capture environment is Linux/POSIX, using Go's confined root
  file APIs. Symlinks (including internal ones), submodules, sparse index
  entries, skip-worktree files and conflicts fail in working-tree mode. Committed
  mode does not read index flags or live source. Unsupported paths/objects in
  selected trees fail explicitly. No sandbox for
  agent execution is claimed by this capture implementation.
- Git is run without ambient Git override variables or global/system config.
  Filesystem monitors, hooks, lazy fetches, replacement objects, external diffs,
  text conversion and clean/smudge filters are not used for capture.
- The user's index and object database are not modified. Baseline blobs are
  read directly, and line differences are computed from captured temporary
  bytes rather than a second read of a changing live file.
- Limit: 2,000 files per side, 4 MiB per file/listing/diff subprocess output,
  and 64 MiB combined captured base/workspace bytes. Over-limit input fails;
  it is not silently truncated. The CLI has a one-minute deadline.
- Binary/non-UTF-8 changes and deletion-only files count as changed files, but
  do not supply added text anchors. Reports must still account for their coverage.
- Tracked secrets are not automatically removed in this slice. The manifest
  quotes changed source lines and can contain confidential information. No
  provider receives it; use shared [disclosure preparation](preparation.md)
  before agent use. The raw capture diagnostic does not apply that policy.

These are explicit first-slice constraints, not permanent enterprise limits.
There is no provider invocation, publication, verification pass, persistent
index, database, SDK, or live model-quality evaluation in this command.
