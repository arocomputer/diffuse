# src

A map of the code for people and agents working on Diffuse. Read this first; it says what
lives where, what may import what, and where to make a change. Product behavior is in
[docs](../docs/how-it-works.md), commands and checks are in
[development](../docs/development.md).

A review runs one pipeline: **capture** the change, **withhold** what must not leave the
machine, **pin** its identity, hand it to a **reviewer**, **validate** the report, **save**
it, then print or publish it. Every package below serves one step of that.

## Packages

| Package | Owns | Imports |
| --- | --- | --- |
| `core` | The report contract: findings, anchors, identity, deterministic validation. No I/O. | none |
| `workspace` | Everything that touches Git or the filesystem: capture, diff, the withheld-file policy, the frozen `Source` a reviewer reads. | `core` |
| `engine` | The review workflow (`Prepare`, `Review`), the `Investigator` interface every reviewer implements, and the result types they return (`Profile`, `Stats`, `Result`). | `core`, `workspace` |
| `harness` | The `diffuse` reviewer: a bounded model loop with two read-only tools (`read`, `search`) over the frozen source, speaking Chat Completions or Anthropic Messages. No shell, no network tool. | `core`, `engine`, `workspace` |
| `agent` | The Claude Code and Codex reviewers: runs the vendor CLI as a sandboxed child process (bubblewrap) on a read-only copy, and checks sign-in. | `core`, `engine`, `workspace` |
| `reviewer` | Turns the configured reviewer into a running `Investigator`. The only place that knows both `harness` and `agent`. | `agent`, `config`, `engine`, `harness`, `managed` |
| `managed` | Diffuse's own pinned copies of the agents: version, download URL and SHA-256 per platform, install, repair. | `home` |
| `config` | `~/.diffuse/config.toml`: one flat reviewer, strict parsing, defaults. | `home` |
| `providers` | The provider table (endpoint, key variable, default model), generated from models.dev by `./x providers`. Data only. | none |
| `records` | Local review history under `~/.diffuse/reviews`; keeps the newest 50 per repository. | `core`, `engine`, `home` |
| `github` | Posting a result to a pull request, once. | `core`, `engine` |
| `home` | Where `~/.diffuse` is and how files are written there (private, atomic). | none |
| `ui` | Terminal output: colors only on a terminal, the arrow-key `Select`, progress. | none |
| `cli` | The `diffuse` program (`package main`): commands and flags. Wires everything together. | all of the above |

`scripts/` holds developer tools that are not part of the program (`check.go`, `evals`,
`providers`, `sbom`); `./x` runs them.

## The rules

- **Reviewers are peers.** `harness` and `agent` never import each other; both return the
  types in `engine`. A new reviewer is a new package that implements `engine.Investigator`
  and is wired in `reviewer`.
- **`core` and the leaf packages import nothing** from this module, and `core` does no I/O.
- **Dependencies point down this table.** A package may import only what its row lists.
  `./x check` enforces both this and that every package here has a row.
- **The reviewer never decides what is true.** It proposes findings; `core` validation
  keeps only those anchored on a real added line and quoting it verbatim.
- **Repository content and reviewer output are untrusted.** Do not execute them, and do
  not let either reach a credential. Provider keys stay out of agent processes; the
  agent's sign-in lives only in its own directory under `~/.diffuse/agents`.

## Where do I change...

| I want to... | Go to |
| --- | --- |
| add a model provider | `scripts/providers` (the generator), then `./x providers` regenerates `providers/table.go`; hand-pick its default model there |
| bump Claude Code or Codex | `managed/managed.go`: version, URLs and every SHA-256 together (Codex also has a helper to bump) |
| change a flag an agent runs with | `agent/agent.go` (`arguments`); sandbox rules are in `agent/sandbox.go` |
| change what the reviewer is told | `agent/prompt.go` (agents), `harness/prompt.go` (diffuse) |
| change what is withheld from a reviewer | `workspace/disclosure.go` |
| change what counts as a valid finding | `core` (and its tests) |
| change a command or flag | `cli/<command>.go`; keep `cli/completions.go` in step |
| change the setup list | `cli/menu.go` (the choices), `ui/select.go` (the widget) |
| change the config file | `config/config.go`; update [configuration](../docs/configuration.md) |
| add a reviewer | a new package like `agent` or `harness`, wired in `reviewer/reviewer.go` |

## Conventions

- Short, lowercase, one-word file names where the purpose stays clear; a matching
  `_test.go` beside each file. Split a package by responsibility, not by size.
- Comment each package, type and function with its purpose and contract. Update the
  comment and the docs with the code.
- Tests use no network, provider account or model call. Capture tests build their own
  disposable local Git repositories.
- Add a package only for a concrete responsibility, never for a framework you might want.
