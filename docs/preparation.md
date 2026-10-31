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
5. Write private `base/` and `head/` trees from copies only, without `.git`.

The returned `Prepared` owns source and artifact lifecycle. `Request()` and
`Exclusions()` return copies. Always call `Close()` after use, including failed
execution. `Validate(report)` checks source integrity before deterministic report
validation. It rejects modified/missing/extra files, unexpected directories,
symlinks and permission changes. This is a quiescent lifecycle check, not atomic
verification against concurrent attackers. There is no resume/transport format.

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

The artifact parent must be operator-controlled. Owned directories are mode 0700;
files are 0400 regardless of captured executable bits. Normal cleanup removes
only the owned temporary directory. Forced kills may leave artifacts. Protect
temporary storage; deletion is not secure erasure.

This is **not a process sandbox**. Same-UID processes can alter permissions or
read other host files. No external agent process may be launched against this alone: isolation,
credential separation, safe configuration discovery, resource budgets and
cancellation still need implementation and platform verification. No original
checkout access should be granted to an agent. The implemented API runner avoids
external process execution entirely: its tools use private in-memory source
copies, not host paths. See [review](review.md).
