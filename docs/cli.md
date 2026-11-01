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
| `init [--name NAME] [--endpoint URL] [--model ID] [--api-key-env VAR]` | Write an execution profile to `~/.diffuse/config.toml`, prompting for missing answers |
| `settings list\|get KEY\|set KEY VALUE\|unset KEY\|path` | Inspect and edit the configuration |
| `review [--profile NAME] [--base REV]` | Review committed branch changes with the default profile; `--endpoint`, `--model`, `--api-key-env` and budget flags override it |
| `review --working [--include-untracked]` | Review working-tree changes instead of committed ones |
| `review --database-env NAME --scope SCOPE --job-key KEY ...` | Opt in to durable execution and history |
| `review show\|status\|cancel ID [--database-env NAME] [--format text\|json]` | Read or cancel a persisted review; no model call |
| `database migrate [--database-env NAME]` | Apply checksummed review-store migrations |
| `debug capture [--base REV] [--committed \| --include-untracked]` | Print a local change manifest; calls no provider |

`review --help` and `review show --help` print the flags, budgets and
disclosure rules for that command. See [review](review.md) for the full flag
list, [capture](capture.md) for input semantics and [storage](storage.md) for
durable mode. Environment variables and credentials are in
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
| `4` | Partial review, whether or not it has findings; also a superseded durable result |
| `130` | Cancelled by interrupt or termination |

A superseded job without a stored result is a conflict (`3`).

### `review show`, `status`, `cancel`

`0` when the inspection or cancellation succeeded, regardless of the saved
outcome. `2` for invalid arguments or a missing database URL. `3` for a
database or lookup failure. `show` returns `4` when the job has no terminal
report yet.

### `init`, `settings`

`0` success, `1` `settings get` of an unset key, `2` invalid arguments or an
unusable value, `3` unreadable or invalid configuration.

### `debug capture`, `database migrate`

`0` success, `1` capture, read, resolve or output failure (`debug capture`
only), `2` invalid arguments, `3` database failure (`database migrate`).
Interrupt or termination cancels capture; its handled failure returns `1`.
No review was completed merely because capture returned zero.
