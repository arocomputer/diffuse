# Shared review preparation

`engine.Prepare(ctx, directory, options)` is a real backend operation usable by
local and future server callers. Preparation itself does not run an agent,
upload source or persist review history. `Prepared.Review` subsequently runs a
bounded model API investigation. The raw `capture` diagnostic does not apply
these rules.

## Flow and ownership

1. Capture bounded local committed or working-tree input.
2. Inspect both revisions and clone admitted bytes under operator policy.
3. Strip excluded added-line quotes while retaining the full changed-file set.
4. Bind admitted trees, policy and exclusion reasons into `ContextDigest`.

The returned `Prepared` holds admitted source in memory only and needs no cleanup.
`Request()` and `Exclusions()` return copies. `Validate(report)` runs deterministic
report validation against the pinned input. There is no resume/transport format,
and no on-disk workspace: a future external-agent adapter that needs one must
add and verify it then.

## Disclosure policy

Policy comes from the operator, not repository-controlled configuration. Current
automatic rules withhold `.env` and `.env.*`, credential filenames, private-key
filenames/extensions, common agent instruction/configuration paths, and content
with private-key or selected GitHub/AWS credential markers. Either revision can
cause both sides of a path to be withheld. Reasons never quote content.

`Policy.Allow` and `Policy.Deny` accept exact captured paths only. Unknown,
unsafe, duplicate or conflicting overrides fail. Allows override automatic
rules; denies always withhold. Overrides change context identity even when they
admit the same bytes. Exclusions are sorted and deterministic.

These deliberately conservative rules produce false positives and miss secrets.
They are not a complete secret scanner or prompt-injection defense. An explicit
allow can disclose real credentials; inspect policy before provider execution.
Excluded changed files cannot be reported reviewed or permit a completed result.
Excluded context-only files are visible in `Exclusions()` but not changed coverage.

## Filesystem boundary

Preparation writes no files. Admitted source lives in process memory, so swap,
core dumps and the provider request are the remaining disclosure surfaces.

This is **not a process sandbox**. No external agent process may be launched against this alone: isolation,
credential separation, safe configuration discovery, resource budgets and
cancellation still need implementation and platform verification. No original
checkout access should be granted to an agent. The implemented API runner avoids
external process execution entirely: its tools use private in-memory source
copies, not host paths. See [review](review.md).
