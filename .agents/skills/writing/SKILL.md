---
name: writing
description: Write or rewrite prose the way a person would say it to the reader. Use on a changelog, release notes, a README, a docs page, a pull request description or an issue.
disable-model-invocation: true
---

# Writing

Write to one reader, the way you would say it to them. Keep every fact. Leave the reader with what changed and what to do.

## Scope

Use the text or files you were given. Otherwise use the prose in the change against the base branch, default `main`, including working tree files. Prose is anything a person reads: Markdown, `CHANGELOG.md`, pull request and issue text, release notes, interface labels and error messages. Leave code, identifiers, commands, quoted output and legal text alone. Match the file's existing shape; a changelog parser or template may depend on it.

## Before you write

1. Name the reader. Who is this for, and what did they come for?
2. Find the news. What can they do now, or what no longer breaks or slows them? Take it from the diff or the code. Use the real command, number or limit.
3. Size the moment. A first release or a requested feature is big. A routine fix is small. Most writing is small: one fact, plainly.

## Draft

- Open with the news. How you got there comes after, or not at all.
- Put the command, link or file the reader needs in the first two sentences.
- Use the reader's words. Explain a project term the first time it appears.
- Say "you", use the present tense and contractions.
- Say each fact once. Do not repeat the title in the first sentence.
- Get interest from a concrete fact, not an adjective. "It needs only Bun" works; "blazing fast" does not.
- Give your view: what you would choose, what is rough, what is not supported yet.
- Celebrate once at the top, at the size of the moment. A large moment can make a claim in the title. A small one does not need a title or an exclamation mark.
- When something went wrong, say what happened and the next step. Do not blame the reader or make a joke.
- Mix sentence lengths. Read the result aloud and cut what you would not say.

## Cut

Read one sentence at a time and ask what the reader learns. Delete it when it:

- repeats the title or the sentence before it;
- describes how the work was built or tested rather than what it does;
- states a fact already stated;
- gives nothing the reader can use or check.

Then check the shape:

- A release paragraph is at most three sentences.
- A README opening is at most two sentences.
- A changelog bullet is one plain sentence about what the reader can do now.
- A pull request description opens with one human sentence, then the facts.

## Match the piece

| Piece | Voice |
| --- | --- |
| Release title and paragraph | Most voice. One clear claim at the size of the moment. |
| README opening, guide introduction | Some. Say what it is for as you would aloud. |
| Pull request description, issue reply | One human sentence first, then facts. |
| Changelog bullet | Plain. What the reader can do now. |
| Reference, interface text, error message | None. Exact meaning and next step. |
| Code comment, commit subject | None. What it is or does. |

## Never

- Add a fact, number, promise or comparison the source does not support.
- Use hype words such as blazing, seamless, powerful, effortless, revolutionary, supercharge or game-changing.
- Add emoji unless the file already uses them.
- Break a file's format, rename a setting or command, or change a quoted string.
- Leave AI tells in the result: filler, formulaic openers, "not just X but Y", forced triads, buzzwords or chatbot closings.
- Claim a check passed when it did not run.

## Finish

Run the `unslop` skill on the result. It comes from pstack's unslop, which this plugin needs. It wins every conflict except one: a release title may keep one figure of speech.

Read the diff against the source facts. Check every command, path, link and number. Report what you changed and what you cut, and name any fact you could not fit.
