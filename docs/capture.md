# Local change capture

`diffuse capture` is an input inspection command, **not a review**. It does not
invoke an agent, fetch a remote, call Aro, execute a build or publish anything.
It is a temporary development diagnostic, not the intended public review
workflow. See [CLI direction](cli.md) for that interface; its branch-review
default must not be confused with this diagnostic's HEAD/dirty-worktree default.

```sh
./x build
./bin/diffuse capture --base HEAD
./bin/diffuse capture --base origin/v2 --include-untracked
```

Use a locally available base appropriate for your checkout; `origin/v2` is this
repository's development base, not a required branch name in reviewed projects.
The base is resolved locally as an exact commit. No implicit fetch or merge-base
selection occurs. The default HEAD comparison includes staged/unstaged tracked
work; specifying another revision includes committed differences as well.
Non-ignored untracked files require the explicit flag; ignored files stay out.
Renames are represented as removal/addition, not inferred identities.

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
  entries, skip-worktree files, conflicts and unsupported paths fail explicitly. No sandbox for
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
  provider receives it; source-disclosure policy is required before agent use.

These are explicit first-slice constraints, not permanent enterprise limits.
There is no provider invocation, publication, verification pass, persistent
index, database, SDK, or live model-quality evaluation in this command.
