# CLI reference

The commands below are implemented. Planned commands and the direction of the
interface are in the [delivery plan](plan.md#command-surface). Flags use the
standard Go parser: `-flag` and `--flag` are equivalent, and a stored review ID
may appear before or after its flags.

## Commands

| Command | Behavior |
| --- | --- |
| `diffuse`, `help`, `-h`, `--help` | Print top-level help |
| `version`, `--version` | Print the development version; not a release identity |
| `init [--name NAME] [--kind api\|anthropic\|openai\|claude\|codex\|command] [--endpoint URL] [--model ID]` | Write an execution profile to `~/.diffuse/config.toml`; api profiles prompt for missing answers |
| `login [PROFILE] [-- vendor args]` | Sign a `claude` or `codex` profile in with the vendor's own flow ([agents](agents.md)) |
| `doctor [PROFILE] [--format text\|json]` | Check a profile without calling a model: sandbox, the agent starting inside it, sign-in or API key |
| `settings list\|get KEY\|set KEY VALUE\|unset KEY\|path` | Inspect and edit the configuration |
| `review [--profile NAME] [--base REV]` | Review committed branch changes with the default profile; `--endpoint`, `--model`, `--api-key-env` and budget flags override it |
| `review --working [--include-untracked]` | Review working-tree changes instead of committed ones |
| `review --database-env NAME --scope SCOPE --job-key KEY ...` | Opt in to durable execution and history |
| `review show [ID]` | Reopen a saved review; the newest for `HEAD` by default |
| `review status [ID \| --commit SHA]` | One-line state; the exit code reports it |
| `review list [--limit N]` | Newest saved reviews for this repository |
| `review prune [--keep N]` | Delete all but the newest N saved reviews |
| `review --publish` | Post the review and a check run to the CI job's pull request ([github](github.md)) |
| `review --instructions TEXT` | Extra operator guidance for this run (at most 4000 bytes); trusted, shown on stderr, part of the saved-review key, never read from the repository |
| `review --rerun` | Ignore a saved result for identical input |
| `review --verify` | Re-check each finding with a second independent run ([evals](evals.md#agreement-check)) |
| `eval [DIR] [--profile NAME] [--repeat N] [--verify] [--format text\|json]` | Score a profile against labelled cases; sends case source to the provider ([evals](evals.md)) |
| `debug capture [--base REV] [--committed \| --include-untracked]` | Print a local change manifest; calls no provider |

`review --help` and `review show --help` print the flags, budgets and
disclosure rules for that command. See [review](review.md) for the full flag
list and saved reviews, and [capture](capture.md) for input semantics. Environment variables and credentials are in
[configuration](configuration.md).

## Exit codes

The exit code reports the execution, never whether the code is correct.

### `review`

| Code | Meaning |
| --- | --- |
| `0` | Completed with no findings; not proof the code is safe |
| `1` | Completed with findings |
| `2` | Invalid arguments or execution configuration; no model request |
| `3` | Preparation, provider, budget, output, validation or output failure |
| `4` | Partial review, whether or not it has findings |
| `130` | Cancelled by interrupt or termination |

### `review status`

| Code | Meaning |
| --- | --- |
| `0` | A completed review exists; findings do not change this |
| `1` | No matching review |
| `2` | Invalid arguments, not a Git repository, or an ambiguous ID prefix |
| `3` | The review is still running |
| `4` | The review failed or is partial |
| `5` | The review was cancelled or interrupted |

Whether a completed review reported findings is read from `review show --format json`.

### `review show`, `list`, `prune`

`0` success, `1` no matching review (`show`), `2` invalid arguments, `3` unreadable
history. `show` of a review with no result yet returns the matching `status` code.

### `doctor`

`0` every check passed, `1` a check failed, `2` invalid arguments or no usable profile.

### `init`, `settings`, `login`

`0` success, `1` `settings get` of an unset key, `2` invalid arguments or an
unusable value, `3` unreadable or invalid configuration. `login` returns `1` when the
vendor sign-in fails.

### `eval`

`0` all attempts ran (misses and incomplete runs are in the output, not the exit code),
`2` invalid arguments or profile, `3` unreadable cases, `130` interrupted.

### `debug capture`

`0` success, `1` capture, read, resolve or output failure, `2` invalid arguments.
Interrupt or termination cancels capture; its handled failure returns `1`.
No review was completed merely because capture returned zero.
