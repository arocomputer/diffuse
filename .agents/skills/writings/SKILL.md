---
name: writings
description: Rewrite or write prose so it sounds like the person who built the thing, glad to tell you about it. Changelogs, release notes, READMEs, docs introductions, pull request descriptions. Use for /writings, or when asked to add warmth or personality to writing.
disable-model-invocation: true
---

# Writings

Write the way the person who built it would tell a friend. Keep every fact. Change how it lands.

The usual failure is text that is correct and flat. A month of work reads like a list of diffs.

## Scope

Use the files or text you were given. Otherwise use the prose changed in the diff against the base branch, default `main`, working tree included: Markdown, changelog entries and strings people read. Never touch code, identifiers, commands or quoted output.

## Find the moment

Answer these before you change a sentence.

1. Who reads this, and what do they want from it?
2. What here would they be glad to hear? Something they can now do, something that stopped hurting, something that got faster. Find the number if there is one.
3. Is anything worth a cheer? A first release, a second language, a fix people waited for. Most text has none. Then the job is to be clear and kind, and nothing more.

## Where voice goes

Voice has places. Outside them, stay plain.

| Piece                                               | Voice                                                            |
| --------------------------------------------------- | ---------------------------------------------------------------- |
| A release title and the paragraph under it          | The loudest place. A title can be a short claim: "Ai speaks Go". |
| A README opening, a docs introduction, a guide      | Light. Say what it's for the way you'd say it out loud.          |
| A pull request description, an issue reply          | One human sentence at the top. Then the facts.                   |
| Changelog bullets                                   | Plain. Each says what the reader can now do.                     |
| Reference, API docs, code comments, commit subjects | None.                                                            |
| Errors, security notes, licenses, legal text        | None. Say what happened and what to do.                          |

## How

- Talk to "you". Use contractions.
- Lead with what changed for the reader, not with what you did.
- Let a fact carry the excitement. "Nothing runs beside it" beats "blazing fast".
- One flourish per piece. A second one reads as marketing.
- Earn the cheer. A real first gets one exclamation mark, or one "woohoo", in a release title or its first line. Nowhere else.
- Give credit and admit limits. "TypeScript didn't sit still either." "This doesn't cover images yet."
- Follow a long sentence with a short one.
- Read it aloud. Cut what you wouldn't say to a colleague's face.

## Never

- Never add a fact, a number, a promise or a comparison the source doesn't support. If the good line needs one, ask for it in your report.
- No hype words: blazing, seamless, powerful, effortless, revolutionary, supercharge, game-changing, next-level.
- No emoji, unless that file already uses them.
- No jokes about failures, security, or anything that cost someone their data.
- Don't break the file's own rules: a changelog's shape, a heading scheme, a line width, a parser that reads it.
- Don't rename a thing. Use the name the project uses.

## Then clean

Run the **unslop** skill on what you wrote. Voice wins over it in one case: its rule 32 allows one figure of speech in a release title or an opening line.

## Report

Say what you changed and where the voice went. List each line you wanted to write but couldn't support with a fact, so the owner can supply it.

## Example

Before:

> Added a native Go client supporting all three protocols. Parity with TypeScript is enforced via shared fixtures.

After, as a release title and its paragraph:

> Ai speaks Go
>
> Ai has a second native client. A Go program now gets the same turn as a TypeScript one: the same validation before a tool call reaches you, the same errors, the same limits. Nothing runs beside it and nothing sits under it but Go's standard library.

The facts are the same. The reader now knows what they get.
