# Your first review

Review a branch you're working on. The review sends code to your provider and counts
toward your usage there, so pick a project you're comfortable sharing with it.

[Install Diffuse](install.md#set-up), then open a terminal in that project.

## Preview it

```sh
diffuse review --dry-run
```

This shows the files that would be reviewed, anything held back and where the code
would go. It calls no model and sends nothing.

By default Diffuse compares the commits on your branch with the repository's default
branch. If it can't tell which branch that is, name it with `--base main`. To review
edits you haven't committed, add `--working`.

## Run it

```sh
diffuse review
```

While it works, you'll see the last few things it read or searched for. That view is
temporary. The result replaces it, and might look like this.

```text
  Return a nil slice when no names match

  The search handler now sends null for an empty result.

  Findings (1)

    [P1] Empty searches return null
    search.go:7
    When no names match, the handler encodes a nil slice as null. Clients
    expect an array. Initialize hits to an empty slice.

    7 │ var hits []string

  Coverage   1 of 1 file reviewed
  Review     main…HEAD · deepseek-v4.1-flash · 34s
  Reopen     diffuse review show 0123456789abcdef
```

## Read the result

The title and description say what the reviewer thinks your change does. If that's
wrong, be wary of the findings too.

Each finding has a priority.

| Priority | Meaning |
| --- | --- |
| `P0` | Critical harm it could demonstrate, such as lost data, unauthorized access or a wide outage |
| `P1` | Most real regressions |
| `P2` | A regression with limited impact |

**Coverage** says how many changed files were read in full. A partial review starts with
a warning that explains what's missing.

## Fix it and check again

Change the code, then ask about the earlier findings. Use the ID from your own review.

```sh
diffuse review --working --recheck 0123456789abcdef
```

Diffuse looks at the current code and marks each earlier finding as fixed or still there.
It also reviews your new change.

From here, [tell Diffuse about your project](guidance.md), learn
[what else a review can do](reviews.md) or [review pull requests](machine.md).
