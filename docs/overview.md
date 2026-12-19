# What is Diffuse?

Diffuse is a code reviewer you run yourself. It reads a change, follows it into the
code that depends on it and reports what breaks, on the line that caused it. You
choose the model it uses.

[Install Diffuse](install.md) to try it on a branch.

## A change that looks fine

Suppose you tidy up a search function in Go. It used to start with an empty slice.
Now it starts with a nil one.

```go
var hits []string
```

Nothing in that file is wrong. But the search handler, in another file, encodes the
result as JSON. An empty slice becomes `[]` and a nil slice becomes `null`. Clients
that expect an array now break on every search with no matches.

## Following it

Diffuse starts with the diff and a short list of likely callers, implementations,
tests and contracts. It can search the remaining files on demand. Here it finds the handler, reads how it uses the result and checks whether
anything turns `nil` back into an empty array on the way.

If something does, there's nothing to report. If nothing does, the finding goes on
the line you changed.

```text
  1. [P1] Empty searches return null
    search.go:7
    When no names match, the handler encodes a nil slice as null. Clients
    expect an array. Initialize hits to an empty slice.

    6 6    func find() []string {
    7    -     hits := []string{}
  ›   7  +     var hits []string
    8 8        return hits
    9 9    }
```

**Every finding has to quote a changed line exactly.** Diffuse checks the quote against
the code it captured and refuses one that doesn't match. That proves the line is real.
It doesn't prove the bug is, so read the explanation before you act on it.

## Knowing what was read

Diffuse keeps track of which changed lines the model was shown. A review is only
**completed** once it has been through every one of them. If it ran out of time, or a
changed file was [held back](privacy.md#what-is-held-back), the review is **partial**
and says why.

A completed review with no findings isn't proof that a change is safe. It means the
reviewer read all of it and reported nothing.

## Where it runs

- **Before you push.** [Review a branch or uncommitted work](reviews.md) from your terminal.
- **On pull requests.** Let [a machine you trust](machine.md) or [your CI](ci.md) review
  them and [comment on GitHub](comments.md).

Diffuse never edits your code or runs it. It sends the files it needs to
[the provider you choose](providers.md), and you can
[preview what it can read](privacy.md#check-before-you-send) first.

[Run your first review](first.md) to see it on your own change.
