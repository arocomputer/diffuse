# Proposed CLI roadmap

Diffuse should provide a review-focused terminal workflow: inspect changes,
understand findings, and manage review execution without leaving the terminal.
This is a proposed roadmap, **not a command reference for implemented features**.
Today `help`, `version`, the `capture` diagnostic and an explicitly configured
API-backed `review` are implemented. See [review](review.md) and
[configuration](configuration.md) for current flags and exit codes. The shorthand
examples below remain proposals, not the current command reference.

## First public workflow (planned)

```sh
diffuse review
diffuse review --base main
diffuse review --working-tree
diffuse review --instructions "focus on error handling"
diffuse review --json
diffuse review --text
```

- Default: review committed changes from the current branch's merge-base with
  the selected base. Discover the repository's default branch from local Git
  metadata, and explain how to choose a base if discovery is ambiguous. Do not
  silently fetch or guess that every repository uses `main`.
- `--base` selects the comparison branch/revision; `--working-tree` explicitly
  adds staged/unstaged tracked edits to the branch review. Untracked files need
  a further explicit inclusion option. Exact flags remain subject to testing.
- Capture immutable base/head source for branch review. The diagnostic's
   `--committed` mode supplies committed-only source and context. The implemented
   review command uses shared preparation and captured-only API tools; external
   agents still need proven process isolation. Do not quietly use dirty files
   while claiming to review a committed head.
- Human-readable comments first; plain text when piped; explicit JSON for tools.
  Findings must explain a concrete failure and location, not dump agent chatter.
- Support a diff layout after basic findings are useful. Rendering must consume
  captured source, not reread a changed live file to build excerpts.

The internal workspace `capture.go` remains appropriate: capture describes the
operation that pins review inputs. `src/cli/capture.go` is just diagnostic command
wiring. When the real review workflow exists, move the diagnostic to a debug
surface or remove it; do not make users orchestrate capture and agents manually.

## History and subsequent commands

| Command | Purpose and prerequisite |
| --- | --- |
| `review show ID` | Implemented with optional PostgreSQL persistence; reopen validated saved output. |
| `review status ID`, `review cancel ID` | Implemented persisted state inspection/cancellation; no model call. |
| `review --resume` | Continue only a genuinely resumable run with matching input/config identity. Never restart blindly and call it resume. |
| `config [PATH]` | Explain effective review rules/instructions, their origin and precedence. |
| `settings` | Local presentation and server/agent preferences; not team administration hidden in the CLI. |
| `agent ...` | Inspect/configure supported execution and authentication methods without putting keys in process arguments. |

Define documented script exit codes when these operations exist. Status
completion and presence of findings must be separate; a completed review with
bugs must not be reported as an execution failure. Partial coverage must never
be mistaken for a clean completed review.

## Independent operation

Diffuse must work locally without an
Aro account, service API key, origin remote, or tier entitlement. Bring an
agent/subscription/key/local model through a supported execution profile.
Authentication to an optional self-hosted server is a separate concern from
provider authentication; no remote server is required for local review.

Sensitive source disclosure controls must exist before agent calls, with
visible exclusions and explicit, scoped overrides. An override for one file
must not disable checks for every file. Re-evaluate authorization and captured
input identity on resume. Do not silently switch providers when auth/budgets fail.

Credit tiers and mandatory cloud login are outside this roadmap. Defer automatic
updates, autonomous fixes and a full terminal UI until one bounded review works
well. Useful findings and dependable input/status semantics are the first
acceptance criteria.
