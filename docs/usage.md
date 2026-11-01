# Usage

```text
diffuse setup      choose how Diffuse reviews (Claude Code, Codex or a model API) and get it ready
diffuse review     review your changes
diffuse doctor     check the reviewer works, without calling a model
diffuse update     bring Diffuse's own copies of Claude Code and Codex to the pinned versions
diffuse uninstall  remove what Diffuse installed; --dry-run shows it first
diffuse paths      show where Diffuse keeps things, and how big they are
diffuse completions bash|zsh|fish   print a shell completion script
diffuse init       write a named profile directly (scripting; setup is the guided way)
diffuse settings   list | get | set | unset | path
diffuse version
```

The first `diffuse review` on a new machine runs `setup` for you when you are at a terminal.
`setup` offers Claude Code, Codex, a provider with your key in the environment (Anthropic,
OpenAI, OpenRouter, OpenCode, or Google, xAI, DeepSeek, Mistral, Ollama, LM Studio) or your
own Chat Completions URL. For Claude Code and Codex it installs Diffuse's own pinned copy
and signs it in ([agents](agents.md)); for a provider it fills in the endpoint, key variable
and a default model ([configuration](configuration.md#providers-and-kinds)). In a script,
`diffuse setup --reviewer claude|codex|<provider>|api [--model M] [--endpoint URL]` asks
nothing.

Everything about how a review runs (provider, model, key variable, time and request
budgets, sandbox) lives in the profile ([configuration](configuration.md)); `review`'s
flags only say what to review.

## Housekeeping

Everything Diffuse stores lives in one directory, `~/.diffuse` (or `DIFFUSE_HOME`):
`config.toml`, `agents/` (its own Claude Code and Codex, about 300 MB each) and
`reviews/`. `diffuse paths` prints each location with its size.

`diffuse uninstall` removes the managed agents, the large part, and keeps your config and
saved reviews. `--all` removes those too, and the empty directory. `--dry-run` lists what
would go and removes nothing; without `--yes` it asks first, and from a script it refuses
unless you pass `--yes`. It refuses a `DIFFUSE_HOME` that is `/` or your own home
directory. It never touches an agent you installed yourself, and it cannot remove the
`diffuse` program, which you delete the way you installed it.

`diffuse completions zsh` (or `bash`, `fish`) prints a completion script: for example
`source <(diffuse completions bash)`, or `diffuse completions fish > ~/.config/fish/completions/diffuse.fish`.

## review

```sh
diffuse review                       # committed work on this branch since the merge-base
diffuse review --base origin/main    # against a specific revision
diffuse review --working             # uncommitted changes against HEAD
diffuse review --working --include-untracked
diffuse review --instructions "focus on error handling"
diffuse review --dry-run             # show what would be sent, call nothing
```

| Flag | Meaning |
| --- | --- |
| `--base REV` | Compare against this revision. Default: the repository's default branch, found from local Git metadata (a single remote HEAD); if that is ambiguous you must pass one. Nothing is fetched. |
| `--working` | Review uncommitted work against an exact base (default `HEAD`) instead of committed branch work. |
| `--include-untracked` | With `--working`, include non-ignored untracked files. |
| `--instructions TEXT` | Extra guidance for this run, at most 4000 bytes. Trusted (it is yours, not the repository's), echoed on stderr, and it cannot override the output format or the withheld files. |
| `--profile NAME` | Use this profile instead of the default. |
| `--format text\|json` | Output format. JSON includes the validated report, profile digest, statistics, exclusions and `review_id`. |
| `--publish` | Post the result to the GitHub pull request this CI job runs for ([github](github.md)). |
| `--dry-run` | Print the changed files, commentable lines, withheld files and destination, then stop. No model call, no history, and no working profile needed. |
| `--allow-path P` / `--exclude-path P` | Send one exact withheld file anyway / withhold one exact file. Repeatable. Allowing a sensitive file can disclose credentials. |

A review sends admitted source to the endpoint or agent in your profile. Withheld files
(see [how it works](how-it-works.md#what-is-withheld)) are shown on stderr before the
request. Output escapes control and bidirectional characters so model text cannot move
your cursor or forge status lines.

## Saved reviews

Every review is saved as `~/.diffuse/reviews/<repository>/<id>.json` (private, written
atomically). The ID derives from the pinned input, the profile and any instructions, so
reviewing the same input again overwrites one record; a review always runs. A `running`
marker is written first, so a killed run later reads as `interrupted`. If history cannot
be written, the review still runs and says so. Records quote changed source: protect
`~/.diffuse`. They hold no credentials, transcripts or full source trees.

| Command | Behavior |
| --- | --- |
| `review show [ID]` | Reopen a review; no ID means the newest for `HEAD`. A unique prefix of four or more characters works. `--format json` for scripts. |
| `review status [ID \| --commit SHA]` | One line; the exit code reports the state. |
| `review list [--limit N]` | Newest reviews for this repository. |
| `review prune [--keep N]` | Delete all but the newest N (default 50). |

## Exit codes

The exit code reports the execution, never whether the code is correct.

| `review` | Meaning |
| --- | --- |
| `0` | Completed with no findings (not proof the code is safe) |
| `1` | Completed with findings |
| `2` | Invalid arguments or profile; no model request was made |
| `3` | Preparation, provider, budget, output or validation failure |
| `4` | Partial review, with or without findings |
| `130` | Cancelled |

| `review status` | Meaning |
| --- | --- |
| `0` | A completed review exists (findings do not change this) |
| `1` | No matching review |
| `2` | Invalid arguments, not a Git repository, or ambiguous ID prefix |
| `3` | Still running |
| `4` | Failed or partial |
| `5` | Cancelled or interrupted |

`show`, `list`, `prune`: `0` success, `1` nothing matched (`show`), `2` bad arguments,
`3` unreadable history. `doctor`: `0` all checks passed, `1` a check failed, `2` no
usable profile. `setup`: `0` ready, `1` install or sign-in failed, `2` bad arguments, `3` unreadable
config. `update`: `0` done, `1` a download failed. `init`, `settings`: `0` success, `1` for
`settings get` of an unset key, `2` bad arguments or value, `3` unreadable config.
