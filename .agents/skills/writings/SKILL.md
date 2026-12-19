---
name: writings
description: Write or rewrite prose the way a person would say it to the reader. Use for /writings, on a changelog, release notes, a README, a docs page or a pull request description.
disable-model-invocation: true
---

# Writings

Write to one reader, the way you would say it to them. Keep every fact. Change what the reader takes away.

Flat text is the usual failure: a changelog that lists diffs, a README that explains the design before it says what the thing is for. Hype is the other failure. Voice is neither. It is someone who knows the work telling you what matters about it.

## Scope

Use the files or text you were given. Otherwise use the prose in the diff against the base branch, default `main`, working tree included. Prose is anything a person reads: Markdown, changelog entries, pull request descriptions, interface text, error messages. Leave code, identifiers, commands, quoted output and legal text alone.

## Before you write

1. **Name the reader.** Who opens this, and what did they come for?
2. **Find the news.** What can they do now, or what no longer breaks or slows them? Take it from the diff, the pull request or the code, with the command or the number.
3. **Size the moment.** A first is big: a first release, a second language, a fix people asked for. A routine fix is small. Most writing is small, and small writing is plain and kind.

## Write

- Open with the news, in the reader's words. How you got there comes second, or not at all.
- Say "you". Use contractions and the present tense.
- Get the excitement from a fact. "Nothing runs beside it" does more than "blazing fast".
- Have a view. Say what you would pick, what is rough, and what isn't supported yet.
- Celebrate once, at the top, at the size of the moment. A big moment can take a title that makes a claim, and one exclamation mark. A small one takes neither.
- When something went wrong, say what happened and what to do next. Don't blame the reader, and don't joke.
- Mix sentence lengths. Read it aloud, and cut what you wouldn't say to the reader's face.

## How much voice

| Piece                                               | Voice                                          |
| --------------------------------------------------- | ---------------------------------------------- |
| A release title and the paragraph under it          | The most. This is where a big moment goes.     |
| A README opening, a docs introduction, a guide      | Some. Say what it's for as you'd say it aloud. |
| A pull request description, an issue reply          | One human sentence first. Then the facts.      |
| Changelog bullets                                   | Plain. Each says what the reader can now do.   |
| Reference, API docs, code comments, commit subjects | None.                                          |
| Errors, security notes                              | None. What happened, and what to do.           |

## Never

- Never add a fact, a number, a promise or a comparison the source doesn't support.
- No hype words: blazing, seamless, powerful, effortless, revolutionary, supercharge, game-changing.
- No emoji, unless the file already uses them.
- Don't break the file's format. A changelog has a shape, and a parser may read it.
- Don't rename anything. Use the project's name for it.

## Finish

Run the **unslop** skill on the result. It wins every conflict but one: a release title or an opening line may keep one figure of speech, against its rule 32.

**Reply:** what you rewrote, where the celebration went and why, and each line you wanted but couldn't write, with the fact it needs.

## Examples

A big moment. Before:

> Added a native Go client supporting all three protocols. Parity with TypeScript is enforced via shared fixtures.

After, as a release title and the paragraph under it:

> Ai speaks Go
>
> Ai has a second native client. A Go program now gets the same turn as a TypeScript one, with the same checks before a tool call reaches you, the same errors and the same limits. Nothing runs beside it, and it needs only Go's standard library.

A small one. Before:

> Fixed an issue where streamed text could be lost in certain edge cases.

After:

> A stream that ends without the text it already showed you now fails with an error. Before, you got an empty reply.
