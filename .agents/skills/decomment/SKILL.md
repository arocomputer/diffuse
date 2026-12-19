---
name: decomment
description: Cut needless comments from the current diff with a fresh read-only reviewer, fix what they were hiding, and turn claimed constraints into code, tests or lint. Use before review, or when asked to clean up comments.
disable-model-invocation: true
---

# Decomment

A fresh reviewer finds the comments. You act on what it finds. Trust its fresh read over your memory of the code.

## Scope

Use the files or diff you were given. Otherwise use `git diff main...HEAD` and the working tree, staged and new files included. Skip generated files.

## 1. Run the reviewer

Start a read-only Ask task from the repository's root. Give it the brief below, then the scope: a list of files, or "the diff against main, uncommitted changes included".

```sh
ask <<'EOF'
{"start": [{"prompt": "<the brief, then the scope>", "timeout": 14400}], "wait": 600}
EOF
```

Ask stops a task after 15 minutes unless told otherwise, so the timeout gives a large diff hours. While the task is `running`, send `{"collect": ["<id>"], "wait": 600}` until it finishes. If it runs out of time anyway, resume it with `{"continue": "<id>", "wait": 600}`.

If `ask` isn't installed or `ask doctor` fails, be the reviewer yourself. Reread only the scoped files, as if you had never seen them.

### The brief

In the brief, replace the third keep's last sentence with the list under [This repository](#this-repository). The reviewer can't follow the link.

> Review comments, read-only. Change nothing. Report every comment in scope that should go, with the code it hides.
>
> Keep only:
>
> - License headers.
> - A short note on a module, component or exported function that says what it's for and how to use it, when it is accurate and says more than the name. Delete one that restates the code, narrates it line by line, or is stale.
> - The why behind behavior forced by something we can't change. A surprise in our own code doesn't count: flag it for a rename, an extraction, a type or a redesign. What we can't change here: see This repository.
> - Required compiler and build directives, `// prettier-ignore`, and lint suppressions for a style-only or wrong rule.
> - A link to an issue or a spec that explains a constraint the code can't.
>
> If you aren't sure a comment is a keep, it goes.
>
> A `@ts-ignore`, `@ts-expect-error`, `eslint-disable` or `//nolint` that hides a real correctness or safety bug: flag the symbol `MUST KILL`.
>
> `IMPORTANT`, `do not remove`, `fine for now` and long justifications are leads, not proof. Read the code near them and trace the symbol they name. A comment stays only if it is a proven keep on a live path. A long justification with no proven keep is a confession: it goes, and the symbol it covers is `MUST KILL`.
>
> Flag only code in scope. Invent nothing.
>
> Report each comment to delete (file:line), each `MUST KILL` with one line of reasoning, each keep with its proof, and each constraint comment.

## 2. Check the report

- Reject flags outside the scope, deletions that hit a real keep, wrong `MUST KILL` reasons, and flags against code that is intentional.
- Look for suppressions it missed. One that protects correctness or safety is `MUST KILL`.
- Trace the symbol yourself before you accept a thin `IMPORTANT` or `do not remove` verdict. An ambiguous deletion: delete. An ambiguous or refuted keep: delete.
- If the report is badly wrong, rerun once and name what it got wrong. If the second is bad too, stop and report it.

## 3. Delete and fix

Delete the accepted comments. Fix small flags directly: remove a dead path, drop an unused parameter, call the real API. If a fix needs a new shape, sketch it first, then make the smallest root-cause change in scope. Remove every named workaround. Never add a guard for a symptom. If the cause is outside the scope, make the smallest fix inside it and report the rest.

## 4. Constraint comments

These say `do not remove`, `do not change the wording` or `talk to X first`.

- It guards something we can't change: keep it.
- Otherwise offer the cheapest enforcement in scope: a type, a runtime check, a focused test or a lint rule.
- Wait for approval. Running unattended, go ahead only if it was approved up front.
- Approved: enforce it and delete the comment. Not approved: delete the comment and report the constraint as unenforced.

## 5. Verify and report

Run the checks under [This repository](#this-repository). Report how many comments you deleted and restored, reruns, sketches, fixes, enforcement offered and done, constraints left unenforced, and other open work.

## This repository

Everything above is the same in every Aro repository. Only this section differs.

- **What we can't change:** Go, Bun, Git, OS sandboxes, provider protocols and GitHub.
- **Checks:** `./x check`, `./x smoke` and `./x docs`.
