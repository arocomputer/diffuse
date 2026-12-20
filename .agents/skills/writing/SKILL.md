---
name: writing
description: Write or rewrite prose the way a person would say it to the reader. Use for /writing, on a changelog, release notes, a README, a docs page or a pull request description.
disable-model-invocation: true
---

# Writing

Write to one reader, the way you would say it to them. Keep every fact. Change what the reader takes away.

Flat text is one failure: a changelog that lists diffs, a README that explains the design before it says what the thing is for. Hype is another. Padding is the third, and the hardest to see, because every sentence in it is true. Voice is someone who knows the work telling you what matters about it, and then stopping.

## Scope

Use the files or text you were given. Otherwise use the prose in the diff against the base branch, default `main`, working tree included. Prose is anything a person reads: Markdown, changelog entries, pull request descriptions, interface text, error messages. Leave code, identifiers, commands, quoted output and legal text alone.

## Before you write

1. **Name the reader.** Who opens this, and what did they come for?
2. **Find the news.** What can they do now, or what no longer breaks or slows them? Take it from the diff, the pull request or the code, with the command or the number.
3. **Size the moment.** A first is big: a first release, a second language, a fix people asked for. A routine fix is small. Most writing is small, and small writing is plain and kind.

## Write

- Open with the news. How you got there comes second, or not at all.
- Put the command or the link the reader acts on in the first two sentences.
- Use the reader's words. A term the project invented stays out unless the reader's docs define it.
- Say "you". Use contractions and the present tense.
- Get the excitement from one plain fact. "It needs only Go's standard library" does more than "blazing fast".
- Have a view. Say what you would pick, what is rough, and what isn't supported yet.
- Celebrate once, at the top, at the size of the moment. A big moment can take a title that makes a claim, and one exclamation mark. A small one takes neither.
- When something went wrong, say what happened and what to do next. Don't blame the reader, and don't joke.
- Mix sentence lengths. Read it aloud, and cut what you wouldn't say to the reader's face.

## Cut

Go through what you have one sentence at a time and say what the reader learns from it. Delete the sentence when the answer is one of these:

- The title again, or the sentence before it again.
- How you built it or how you test it. The reader wants what it does for them.
- A fact already stated. Say each fact once.
- Nothing they can use or check.

Then count. A release paragraph is three sentences at most. A README opening is two.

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

Run the **unslop** skill on the result. It comes from [pstack](https://github.com/cursor/plugins/tree/main/pstack), which this plugin needs. It wins every conflict but one: a release title may keep one figure of speech, against its rule 32.

**Reply:** what you rewrote, what you cut and why, where the celebration went, and each line you wanted but couldn't write, with the fact it needs.

## Examples

A big moment. Before:

> Ai speaks Go
>
> Ai has a second native client. A Go program now gets the same turn as a TypeScript one: the same validation before a tool call reaches you, the same errors, the same limits. Nothing runs beside it and nothing sits under it but Go's standard library. Both clients run one shared set of fixtures, so a stream one accepts, the other accepts too. Install it with `go get aro.computer/ai`.

The first sentence repeats the title. The second lists three things and names none. The third says one fact twice, in figures of speech. The fourth is how it's tested. The command comes last. After:

> Ai speaks Go
>
> Ai now has a Go client. Install it with `go get aro.computer/ai`. It needs only Go's standard library, and it checks every tool call before your code sees it, as the TypeScript client does.

A small one. Before:

> Fixed an issue where streamed text could be lost in certain edge cases.

After:

> A stream that ends without the text it already showed you now fails with an error. Before, you got an empty reply.
