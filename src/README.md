# src

A map of the code for people and agents working on Diffuse. Read this first; it says what
lives where, what may import what, and where to make a change. Product behavior is in
[docs](../docs/how-it-works.md), commands and checks are in
[development](../docs/development.md).

A review runs one pipeline: **capture** the change, **withhold** what must not leave the
machine, **pin** its identity, hand it to a **reviewer**, **validate** the report, **save**
it, then print or publish it. Five packages serve it.

## Reading order

New here? Read three files in this order and the rest falls into place:

1. `engine/review.go`: the pipeline, the `Investigator` every reviewer implements and the
   result it returns.
2. `agents/select.go`: where the reviewer configured in `~/.diffuse/config.toml` becomes a
   running `Investigator`, and which files implement each one.
3. `cli/main.go`, then the `cmd_*.go` command you care about: how a command drives the
   pipeline and prints or publishes the result.

## Packages

| Package | Owns | Imports |
| --- | --- | --- |
| `engine` | The pipeline around the reviewer. Everything that touches Git or the filesystem is in `capture_*.go` and `capture.go`: capture, diff, the withheld-file policy, the frozen `Source` a reviewer reads, and `change.json` (`capture_load.go`, the one writer and reader; its `LoadChange` and `LoadSource` read a materialized directory back for the planned tool server and are not wired into a command yet). The report contract is in `report.go` and `validate.go` (findings with optional severity, anchors, identity, fingerprints, deterministic validation) and does no I/O. The workflow (`Prepare`, `Review`), the `Investigator` interface every reviewer implements, the result types they return (`Profile`, `Stats`, `Result`), the `View` every renderer shows and `Instructions`, the review judgment embedded from `diffuse-instructions.md`. | none |
| `store` | Everything under `~/.diffuse`: where it is and how files are written there (`home.go`, private, atomic); `config.toml`, one flat reviewer (`config.go`, strict parsing, provider defaults); the provider table the `diffuse` reviewer chooses from (`providers.go`, `providers_table.go` generated from models.dev by `./x providers`, data only); local review history, newest 50 per repository (`records.go`). | `engine` |
| `agents` | The reviewers and their wiring. `diffuse_*.go`: the `diffuse` reviewer, a bounded model loop that exposes the review tools as provider function tools, speaking Chat Completions or Anthropic Messages, with no shell or network tool. `vendor_*.go`, `sandbox.go`: the Claude Code and Codex reviewers, the vendor CLI as a sandboxed child process (bubblewrap) on a read-only copy, and their sign-in. `managed.go`: Diffuse's pinned copies of those CLIs (version, URL and SHA-256 per platform, install, repair). `tools_*.go`: the review tools `read`, `search`, `report` (validates one finding at once) and `finish`; a `Session` keeps what was accepted, computes coverage from reads and assembles the report. `select.go`: turns the configured reviewer into a running `Investigator`. | `engine`, `store` |
| `publish` | Posting a result to a pull request: one summary comment edited in place, each finding inline once (by fingerprint), a check run. | `engine` |
| `cli` | The `diffuse` program (`package main`). `main.go` dispatches to one `cmd_*.go` per command (`cmd_review.go`, `cmd_show.go`, `cmd_setup.go` with its choices in `menu.go`, `cmd_doctor.go`, `cmd_update.go` with the self-update in `release.go`, `cmd_uninstall.go`, `cmd_paths.go`, `cmd_completions.go`). Terminal output is `term*.go`: `term.go` (colors and width only on a terminal, steps, progress), `term_render.go` (the review), `term_select.go` (the arrow-key list). Wires everything together. | all of the above |

`scripts/` holds developer tools that are not part of the program (`check.go`, `evals`,
`providers`, `sbom`); `./x` runs them.

## The rules

- **Reviewers are peers.** Inside `agents`, the files of one reviewer (`diffuse_*.go`,
  `vendor_*.go`, and `claude_*.go` or `codex_*.go` should those adapters be split) never use
  another reviewer's unexported identifiers; shared files (`sandbox.go`, `managed.go`,
  `tools_*.go`, `select.go`) are for everyone. Every reviewer returns the types in
  `engine`. A new reviewer is a new file prefix that implements `engine.Investigator` and
  is wired in `select.go`.
- **`engine` imports nothing** from this module, and its report types and validation do
  no I/O.
- **Dependencies point down this table.** A package may import only what its row lists.
  `./x check` enforces this, that every package here has a row, and the reviewer rule.
- **The reviewer never decides what is true.** It proposes findings through `report`,
  which accepts only one anchored on a real added line and quoting it verbatim;
  `engine.ValidateReport` checks the assembled report again and stays the final
  authority. Coverage is computed from what was read, never from what the model claims.
- **Repository content and reviewer output are untrusted.** Do not execute them, and do
  not let either reach a credential. Provider keys stay out of agent processes; the
  agent's sign-in lives only in its own directory under `~/.diffuse/agents`.

## Where do I change...

| I want to... | Go to |
| --- | --- |
| add a model provider | `scripts/providers` (the generator), then `./x providers` regenerates `store/providers_table.go`; hand-pick its default model there |
| bump Claude Code or Codex | `agents/managed.go`: version, URLs and every SHA-256 together (Codex also has a helper to bump) |
| change a flag an agent runs with | `agents/vendor.go` (`arguments`); sandbox rules are in `agents/sandbox.go` |
| change what the reviewer is told | `engine/diffuse-instructions.md` (the judgment, diffuse reviewer), `agents/tools_session.go` (the tool contract), `agents/vendor_prompt.go` (agents, until they use the tools) |
| change what is withheld from a reviewer | `engine/capture_disclosure.go` |
| change what counts as a valid finding | `engine/validate.go` (and `report_test.go`) |
| change a command or flag | `cli/cmd_<command>.go`; keep `cli/cmd_completions.go` in step |
| change how a review looks | `cli/term_render.go` (terminal), `publish/github.go` (pull request); both read `engine.View`, and golden files under each `testdata` are rewritten with `go test ./src/<pkg> -update` |
| change the setup list | `cli/menu.go` (the choices), `cli/term_select.go` (the widget) |
| change the config file | `store/config.go`; update [configuration](../docs/configuration.md) |
| add a reviewer | new `<name>_*.go` files in `agents`, like `diffuse_*.go`, wired in `agents/select.go` |

## Conventions

- Short, lowercase file names; a role prefix says which part a file belongs to: in
  `agents` the reviewer or shared part (`diffuse_`, `vendor_`, `tools_`), in `cli` the
  command or the terminal (`cmd_`, `term_`). A matching `_test.go` beside each file.
  Split a package by responsibility, not by size.
- Comment each package, type and function with its purpose and contract. Update the
  comment and the docs with the code.
- Tests use no network, provider account or model call. Capture tests build their own
  disposable local Git repositories.
- Add a package only for a concrete responsibility, never for a framework you might want.
