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
| `review [--base REV] [--working [--include-untracked]] [--profile NAME]` | Review committed branch work (or, with `--working`, uncommitted changes) using the default profile |
| `review --dry-run` | Show what would be sent and to whom, without calling anything; needs no working profile |
| `review --instructions TEXT` | Extra guidance for this run (at most 4000 bytes); trusted, shown on stderr, never read from the repository |
| `review --publish` | Post the review and a check run to the CI job's pull request ([github](github.md)) |
| `review --allow-path P` / `--exclude-path P` | Send an exact withheld file anyway / withhold an exact file (repeatable) |
| `review --format text\|json` | Output format |
| `review show [ID]` | Reopen a saved review; the newest for `HEAD` by default |
| `review status [ID \| --commit SHA]` | One-line state; the exit code reports it |
| `review list [--limit N]` | Newest saved reviews for this repository |
| `review prune [--keep N]` | Delete all but the newest N saved reviews |

How a review runs (provider, model, time and request budgets, sandbox) is set in the
profile, not on the command line; see [configuration](configuration.md). Quality
evaluation is development tooling run with `./x evals` ([evals](evals.md)), not a
command.

`review --help` prints the flags. See [review](review.md) for saved reviews and
[capture](capture.md) for input semantics. Credentials are in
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
