# What Diffuse posts

A review on GitHub has up to three parts: a summary, comments on the lines with new
findings, and a check. Diffuse never approves a pull request or requests changes.

## The summary

There's one summary comment for each pull request, and later reviews update it. It has a
short description of the change, a table of findings that link to their lines, and how
earlier findings turned out. Open **Coverage** to see which files were read in full, in
part or not at all.

Your pull request's own title and description aren't changed.

## Comments on lines

Each new finding becomes one comment on the changed line that caused it. If the line
was removed, the comment goes on the old side. If GitHub won't accept a position, the
finding goes in the review's text instead, so it isn't lost.

Diffuse doesn't post the same finding twice, even after edits above it move the line.

## The check

The check is named `diffuse`.

| Result | Meaning |
| --- | --- |
| Success | The review completed with no findings |
| Neutral | There are findings, or the review is partial |
| Failure | The review couldn't finish |
| Cancelled | The run was stopped |

**Findings never fail the check.** You decide what has to be fixed before merging.

## When you push a fix

On the next review, Diffuse looks at its earlier findings again and the summary marks each as
fixed, still there or unverified. A finding that's still there doesn't get a second comment.

The original comment threads stay open for you to resolve. These are a model's judgments,
so look before you do.

In GitHub Actions, reviews run again on a push only if your workflow
[includes `synchronize`](ci.md#github-actions). Each one covers the whole pull request.

## When something moves

If you push during a review, the old one stops posting. Anything already posted stays.
A push at the very moment Diffuse posts can still slip through.

If GitHub can't return the earlier findings, or there are too many to send, the review still
runs but is marked partial.

## What it doesn't do

Diffuse doesn't answer replies, and there's no comment command to start a review. It makes
mentions and images in the model's text inactive before posting, so a review can't notify
someone or load a remote file.

The [publishing notes](contributing/github.md#what-it-posts) have the exact format and limits.
