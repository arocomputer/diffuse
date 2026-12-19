# Commands

Run `diffuse` for the list of commands. Most take `-h` for their own options.

## Review

```sh
diffuse review
diffuse review --working
diffuse review --base origin/main --format json
```

| Flag | What it does |
| --- | --- |
| `--base REV` | Compare with this branch or commit instead of the default branch |
| `--working` | Review uncommitted edits, including new files |
| `--dry-run` | Show the files and destination, and send nothing |
| `--instructions TEXT` | Add guidance for this review, up to 4,000 bytes |
| `--level LEVEL` | Use the `default`, `medium` or `deep` [model](models.md#levels), or choose with `auto` |
| `--verbose` | Show inspections, model selection, usage and the saved review ID |
| `--verify` | [Check new findings](reviews.md#get-a-second-opinion) in a fresh session |
| `--recheck ID` | [Check earlier findings](reviews.md#check-a-fix) from a saved review |
| `--exclude-path PATH` | Hold back this exact file. Repeat for more. |
| `--allow-path PATH` | Send this exact file even though it's held back. Repeat for more. |
| `--no-local` | Leave out your [personal rules and feedback](guidance.md#review-without-them) |
| `--author-lab LAB` | Say [which lab wrote the change](models.md#a-different-lab-from-the-author) |
| `--format FORMAT` | Print `text`, `markdown` or `json`. A dry run has text and JSON only. |
| `--publish` | Post to the [pull request this job is for](ci.md) |
| `--site URL` | Let the reviewer use a [local test site](browser.md) |
| `--video-url URL` | Link recordings served from this address. Needs `--site`. |

`--publish` can't be used with `--working`, because GitHub has no commit to attach the
comments to. `--recheck` is for local reviews and can't be used with `--no-local`.

## Saved reviews

```sh
diffuse history
diffuse history --github OWNER/REPO
diffuse recheck --working
diffuse feedback
diffuse review show --all
```

**history** [opens saved reviews](reviews.md#reopen-a-review) across checkouts.
Add `--github` for recent published summaries. Use `--format json` for scripts.

**recheck** [checks earlier findings](reviews.md#check-a-fix) from the current
branch. Use `--working` for an uncommitted fix and `--dry-run` to preview.

**feedback** lets you [accept, dismiss or clear a decision](guidance.md#feedback-on-a-finding)
on a local finding.

**review show** reopens the newest review of the current commit, or the one you name.
`--all` includes findings that were withdrawn. `--format` works as it does for a review.

## Providers and settings

```sh
diffuse login
diffuse logout openai
diffuse settings
diffuse setup --provider ollama --model MODEL
```

**login** [connects a provider](providers.md) and makes it the default. `--list` shows saved
keys, `--offline` saves a key without checking it and `--migrate` brings older key files
into `auth.json`.

**logout** signs out of the provider you name, or the current one.

**settings** opens the [menu](settings.md#diffuse-settings). `--refresh` downloads the
list of models and exits.

**setup** chooses the provider for reviews, and can set up
[automatic reviews](machine.md). With `--provider`, it asks nothing. Add `--model`,
and `--endpoint` for a custom URL.

## Automatic reviews

```sh
diffuse connect github OWNER/REPO
diffuse up
diffuse status
diffuse logs
diffuse down
diffuse disconnect github OWNER/REPO
```

See [Review on your machine](machine.md). **up** also takes `--foreground`, to run without
installing a service, and `--once`, to check a single time.

## Diagnostics and upkeep

```sh
diffuse doctor
diffuse paths
diffuse update --check
diffuse uninstall --dry-run
diffuse completions zsh
diffuse version
```

**doctor** checks settings, sign-in, pending upgrades, repository context and
automatic review readiness without calling a model. `--online` also
[checks a key](providers.md#check-the-connection). `--format json` is for scripts.

**paths** shows where Diffuse keeps its files and how big they are.

**update** installs a newer release. `--check` only looks. See [Updating](install.md#updating).

**uninstall** removes Diffuse's data with `--all`. `--yes` skips the question. See
[Uninstalling](install.md#uninstalling).

**completions** prints a script for `bash`, `zsh` or `fish`. For Bash, use
`source <(diffuse completions bash)`.

## Exit codes

A review's exit code says how the run went, so a script can act on it.

| Code | `diffuse review` |
| --- | --- |
| `0` | Completed, with nothing to report |
| `1` | Completed, with new findings or earlier ones still there |
| `2` | Bad arguments, or no provider set up. No model was called. |
| `3` | It couldn't finish |
| `4` | Partial, with or without findings |
| `130` | Cancelled |

| Code | `diffuse review show` |
| --- | --- |
| `0` | Shown |
| `1` | No matching review |
| `2` | Bad arguments, or an ID that matches more than one review |
| `3` | Unreadable, or still running |
| `4` | Still running, or stopped before it finished |

**doctor** exits with `0` if every check passed, `1` if one failed and `2` if no provider is
set up. **update** exits with `1` if a check, download or install failed. `update --check`
exits with `0` whether or not there's an update.
