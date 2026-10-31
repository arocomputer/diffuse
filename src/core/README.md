# Core

Repository identity, pinned revisions, diffs, findings, policy, indexing, and
retrieval belong here. Keep deterministic transformations separate from I/O.
Do not import the server, runner, or an agent vendor. Introduce interfaces only
when a concrete use needs one; this is not a plugin framework.

`report.go` defines the first original v2 report contract and deterministic
validation. It accepts trusted, head-side added diff lines from `workspace`.
The capture library supports committed branch input as well as working-tree edits.
Findings must quote an anchor line verbatim and identify the captured change,
including workspace/change digests rather than just HEAD. Deleted-side anchors, multi-line
evidence and findings outside the diff are not supported in this first slice.

Completion and declared file coverage are separate from findings. Partial runs
are not clean reviews, and evidence validation does not prove a bug exists.
Nothing has been mechanically ported from v1; see [the porting map](../../PORTING.md).
