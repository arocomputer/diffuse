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

The terminal shows recent activity while Diffuse reads the change. When the
review finishes, the report appears below it.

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

After committing the fix on the same branch, run `diffuse recheck`. If the fix is
still in your working tree, include it with `--working`.

```sh
diffuse recheck --working
```

Diffuse checks the earlier findings against the current code and reviews the new
change. If it cannot tell whether a fix worked, the review is partial.

From here, [tell Diffuse about your project](guidance.md), learn
[what else a review can do](reviews.md) or [review pull requests](machine.md).
