---
name: decomment
description: Cut needless comments from a change with a fresh review, fix what they were hiding, and turn claimed constraints into code, tests or lint.
disable-model-invocation: true
---

# Decomment

Clean comments in a change with a fresh read. You do both passes: first review without editing, then delete and fix. Do not call an external reviewer or subagent.

## Scope

Use the files or diff you were given. Otherwise use the change against the base branch, default `main`, plus the working tree, staged files and new files. Skip generated files and lockfiles. List the scope before you start.

## 1. Fresh review

Read the scoped files from the top as if you had never seen this change. Do not edit yet. Report every comment that should go, with the code it hides.

Keep only:

- License headers.
- A short note on a module, component or exported function that says what it is for and how to use it, when it is accurate and says more than the name. Delete a note that restates the code, narrates it line by line or is stale.
- The why behind behavior forced by something we cannot change. Read the `Decomment` section of `AGENTS.md` if there is one. If there is no list, that means the runtime, platform, other vendors' protocols and outside services. A surprise in our own code is not a keep: report it for a rename, extraction, type or redesign.
- Required compiler directives, `// prettier-ignore`, and lint suppressions for a style-only or wrong rule.
- A link to an issue or spec that explains a constraint the code cannot.

If you are not sure a comment is a keep, it goes.

Flag a suppression that hides a real correctness or safety bug as `MUST KILL`: `@ts-ignore`, `@ts-expect-error`, `oxlint-disable`, `eslint-disable`, `//nolint` or a similar marker. Name the symbol and the bug in one line.

`IMPORTANT`, `do not remove`, `fine for now` and long justifications are leads, not proof. Trace the symbol they name and read the code around them. A comment stays only when it is a proven keep on a live path. A long justification with no proven keep is a confession: delete it and mark the symbol `MUST KILL`.

Report each comment to delete with file and line, each `MUST KILL` with its reason, each keep with its proof, and each constraint comment.

## 2. Check the report

- Reject flags outside the scope, deletions that hit a real keep, wrong `MUST KILL` reasons, and flags against code that is intentional.
- Look for suppressions the review missed. One that protects correctness or safety is `MUST KILL`.
- Trace the symbol yourself before accepting a thin `IMPORTANT` or `do not remove` claim. Ambiguous deletion: delete. Ambiguous or refuted keep: delete.
- If the report is wrong in a major way, redo the fresh read once and name what the first pass missed. If the second pass is also wrong, stop and report that.

## 3. Delete and fix

Delete the accepted comments. Fix small flags directly: remove a dead path, drop an unused parameter, call the real API. If a fix needs a new shape, sketch it first, then make the smallest root-cause change in scope. Remove every named workaround. Do not add a guard for a symptom. If the cause is outside the scope, make the smallest fix inside it and report the rest.

## 4. Constraint comments

Comments that say `do not remove`, `do not change the wording` or `talk to X first`:

- If the constraint guards something we cannot change, keep the comment.
- Otherwise offer the cheapest enforcement in scope: a type, a runtime check, a focused test or a lint rule.
- Ask before enforcing it if you are running interactively. If approved, add the enforcement and delete the comment. If not approved, leave the comment and report the constraint as unenforced. If you are running unattended, report the proposal instead of changing behavior.

## 5. Verify and report

Run the checks in the `Decomment` section of `AGENTS.md`; if there is no section, run the checks in the repository's contributing guide, or the narrowest test and type or lint check for the files changed.

Report how many comments you deleted and restored, reruns, sketches, fixes, enforcement offered and done, constraints left unenforced, and other open work.
