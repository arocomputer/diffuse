# What leaves your machine

A review sends code to the model provider you chose. Nothing about a local review goes to
Aro, and Diffuse has no telemetry.

## Check before you send

```sh
diffuse review --dry-run
```

This offline preview lists the files in the review and explains any exclusions.
It shows the rules that apply and which provider and model would receive the code.
Add `--format json` to see matched references and the exact commits of
[linked repositories](guidance.md#linked-repositories).
Approved linked files are available to the reviewer and any verifier. A finding
on a public PR can reveal details of the linked implementation.

Your provider can receive the change, any other file in the captured code that the reviewer
reads or searches, your rules and instructions, and earlier findings. Its own terms decide what
happens to them after that. With a [local model](providers.md#local-models), they stay on
your computer.

## What is held back

By default Diffuse doesn't send these.

- `.env` files, private keys and files named like credentials, such as `auth.json`
- Files that contain a private key, or some kinds of GitHub and AWS credential
- Instructions and settings for coding agents
- Symbolic links
- Changed files that aren't text

If either version of a file matches, Diffuse holds back both. If you changed that
file, the review is partial because the reviewer couldn't read the whole change. Instructions
and settings for coding agents are the exception: if the rest was read, the review completes
and lists them as withheld.

**This isn't a secret scanner.** It can miss a secret in an ordinary file, and it can hold
back a harmless one. Use [`--exclude-path` and `--allow-path`](reviews.md#keep-files-out)
to correct it. Repository exclusions, symbolic links and changed binary files are never sent, even if you allow
them.

## What the reviewer can do

The model can read, search and compare the captured code, and report what it finds. It has
no shell, can't edit a file and can't run your project. Diffuse ignores your repository's hooks,
filters and agent settings.

[Claude](providers.md#claude) has the same limits. Claude Code also adds a little
text of its own, such as your operating system and the date.

[Browser checks](browser.md) are the exception, and only run when you add `--site`. They open
pages from your test site, which can run their own scripts.

Code can contain text written to mislead a model. Diffuse treats it as data, and checks each
finding against the real lines, but a model can still be persuaded to miss something.

## What contacts other services

| When you | Diffuse contacts |
| --- | --- |
| Review a change | Your provider |
| Add or check a key | That provider |
| Refresh the list of models | models.dev |
| Run `diffuse update` | GitHub |
| Post a review or run `diffuse history --github OWNER/REPO` | GitHub |
| Turn on [automatic reviews](machine.md) | GitHub, and Aro's service for permission to post |

Aro's service never receives your code, findings, provider key or personal GitHub token.

## What is saved

Saved reviews contain findings and excerpts of the diff. Treat them as private source
code. Diffuse stores your settings and keys alongside them. See
[where files are](settings.md#where-files-are) and [how to delete them](install.md#uninstalling).

While it compares files, Diffuse writes some code to your temporary folder and removes it
afterwards. A crash can leave it behind.

To report a security problem, follow the [security policy](../SECURITY.md).
