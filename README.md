# Diffuse

Diffuse is a read-only code review harness for pull requests and local changes.
It follows a diff into callers and tests, checks findings against the captured
source and reports concrete regressions on the changed lines. You choose the
model endpoint. Local reviews need no Diffuse service. The optional shared
GitHub bot uses a token exchange. Diffuse sends no telemetry.

**Early release.** Diffuse is at v0.1, so commands and settings can still change.

## Quick start

You need macOS or Linux, with Git. To use a release archive or build from source
instead, see [Install Diffuse](docs/install.md).

```sh
brew install arocomputer/tap/diffuse
diffuse login                          # choose a hosted provider and sign in
diffuse settings                       # switch models, manage accounts and set a timeout
diffuse doctor                         # check configuration without a model call
diffuse review --dry-run --base main   # inspect the change and destination
diffuse review --base main             # review committed work
diffuse review --working               # review uncommitted changes
diffuse history                        # browse saved local and GitHub reviews
diffuse recheck                        # check earlier findings after a fix
diffuse feedback                       # accept or dismiss a finding
diffuse review show                    # reopen the latest review for HEAD
diffuse review show --format markdown  # render it as Markdown offline
```

Open [settings](docs/settings.md#diffuse-settings) and choose **Refresh models**
to download the list of tool-capable models from models.dev. Search by provider
or model ID. Reviews and offline checks never refresh this list.

Use `diffuse login chatgpt` for a [ChatGPT subscription](docs/providers.md#chatgpt),
`diffuse login claude` for your own [Claude Code sign-in](docs/providers.md#claude),
or `diffuse login openai` or `diffuse login anthropic` for an API key.
Use `diffuse setup` for environment keys, model selection, local servers and custom URLs.
A loopback server can run without a key. All three [provider protocols](docs/contributing/architecture.md#provider-protocols)
require streaming and tool calls. The [CI job](docs/ci.md) installs nothing from
the reviewed source.

For automatic PR reviews on a trusted machine, see the
[Diffuse Agent setup](docs/machine.md). It uses the
machine's existing provider settings. [Running in CI](docs/ci.md)
is a separate option.

## Working on Diffuse

From a trusted checkout with the pinned Go and Bun versions and a C compiler, run
`./x setup` once, then `./x check`. The suite uses disposable repositories and
local provider stubs. See [development](docs/contributing/development.md) for the individual
checks and [release verification](docs/contributing/development.md#releasing).

| Path | What lives here |
| --- | --- |
| [src/cli](src/cli/) | Commands, interactive setup and terminal output |
| [src/engine](src/engine/) | Git capture, disclosure rules and report validation |
| [src/harness](src/harness/) | Review loop, provider client, prompt and inspection tools |
| [src/publish](src/publish/) | Markdown, inline GitHub comments and check runs |
| [src/services](src/services/) | Shared GitHub App and token exchange |
| [src/store](src/store/) | Local settings and review history |
| [scripts](scripts/) | Checks, provider catalogue and release tools |

Follow a review through the [source map](src/README.md).

## What it guarantees

- **A pinned change.** Findings are bound to the exact base, head and bytes captured,
  not to whatever the files say later.
- **Anchored findings only.** A finding must quote an addition or removal
  verbatim, or the whole report is rejected. An incomplete review is never reported
  as clean.
- **You choose where source goes.** Symlinks are withheld. Sensitive files
  (keys, `.env`, agent configuration) are withheld by default. Use `--dry-run`
  to check the scope and destination before sending source.
- **Read-only tools.** The model can read, search and diff admitted source,
  report findings and recheck earlier issues. Use `--verify` to challenge new findings.
- **Choose [review models](docs/models.md)** by level or
  verification task. Preview automatic selection with `diffuse review --level auto --dry-run`.
- **Optional [browser checks](docs/browser.md).** Enable a disposable local site
  with `--site` to let the reviewer investigate UI bugs and record evidence.
- **The repository can brief the reviewer.** A committed `.diffuse/AGENTS.md`, read
  from the base branch, tells every reviewer the conventions that matter
  ([usage](docs/guidance.md#project-rules)). Optional [context files](docs/guidance.md#context-files)
  point to contracts worth checking. Personal instructions and
  [feedback](docs/guidance.md#feedback-on-a-finding) can guide local runs.

## Documentation

The [guides](docs/README.md) are the user documentation, and aro.computer publishes them.

| Read | For |
| --- | --- |
| [Install Diffuse](docs/install.md) | Homebrew, release archives, source, updating |
| [Your first review](docs/first.md) | Preview, run and read a review |
| [Connect a provider](docs/providers.md) | ChatGPT plans, API keys, local models |
| [Review local changes](docs/reviews.md) | Scope, rechecks, second opinions, saved reviews |
| [Review on your machine](docs/machine.md) · [in CI](docs/ci.md) | Pull requests |
| [Commands](docs/commands.md) · [Settings](docs/settings.md) | Flags, exit codes, the config file |
| [What leaves your machine](docs/privacy.md) | What is sent, held back and saved |
| [Architecture](docs/contributing/architecture.md) · [Harness](docs/contributing/harness.md) | Capture, validation, limits, review quality |
| [Development](docs/contributing/development.md) | Build, test, CI, releases and the published docs |
| [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) | Workflow and reporting |

## License

Apache-2.0, Copyright 2026 Fischer Hunt ([LICENSE](LICENSE), [NOTICE](NOTICE)). The
names and logos are not licensed ([trademarks](TRADEMARKS.md)). The preserved `v1`
branch keeps its own license; v2 contains no v1 code. Questions: [contact@aro.computer](mailto:contact@aro.computer);
licensing: [legal@aro.computer](mailto:legal@aro.computer); vulnerabilities: [security@aro.computer](mailto:security@aro.computer)
privately, as in [SECURITY.md](SECURITY.md).
