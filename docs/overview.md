# What is Diffuse?

Diffuse is a code reviewer you run yourself. It reads a change, follows it into the
code that depends on it and reports what breaks, on the line that caused it. You
choose the model it uses.

[Install Diffuse](install.md) to try it on a branch.

## Following a change

Suppose you change a search function so it returns nothing instead of an empty list
when there are no matches. The change looks harmless until you check another file.
It sends the result to clients that expect a list.

Diffuse starts with your change and a short list of code likely to depend on it.
It searches further as needed. Here it finds the code that sends the result and
checks whether anything handles the difference. If nothing does, the clients
break and Diffuse reports the problem on the line that caused it.

**Every finding has to quote a changed line exactly.** Diffuse checks the quote against
the code it captured and refuses one that doesn't match. That proves the line is real.
It doesn't prove the bug is, so read the explanation before you act on it.

## Knowing what was read

Diffuse tracks which changed lines the model has seen. A review is only
**completed** once it has been through every one of them. If it ran out of time, or a
changed file was [held back](privacy.md#what-is-held-back), the review is **partial**
and says why. Held-back agent instructions, such as `CLAUDE.md`, are listed but don't make it partial.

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
