---
description: "Edit prose to remove AI tells and make it read like a person wrote it"
---

Target: $ARGUMENTS

If no target is given, use the changed prose in the diff against `origin/dev`, including the working tree.

Edit prose to remove the patterns below. Preserve meaning, facts, links, commands, identifiers and the file's format. Leave code alone. Run this as a final pass over the text, not as a reason to rewrite the subject.

## How to pass

1. Read the scope. Use the text or files you were given; otherwise use changed prose in the diff against `origin/dev`, including the working tree.
2. Read it aloud in your head. Mark each sentence that uses a pattern below.
3. Rewrite the smallest span that fixes it. Do not add a fact, remove a caveat or change a name.
4. Compare before and after. If the meaning changed, fix it.
5. Report the changes and anything you left because changing it would lose meaning.

## Cut

- Filler phrases: "in order to" becomes "to"; delete "it is important to note", "it is worth noting", "basically", "really", "very", "quite", "actually" and "simply".
- Sentences that only repeat the title, the previous sentence or the heading.
- Trailing "-ing" clauses that add no fact: "highlighting", "ensuring", "allowing".
- Openers that praise or agree ("Great question"), and closers that offer more help ("I hope this helps", "Let me know if you need anything").
- Generic conclusions and summaries of what was just said.
- Vague attribution such as "experts say" or "studies show". Name the source or delete the claim.

## Word choice

- Prefer "is" or "has" over "serves as", "stands as", "boasts" or "features".
- Use the plain word: "use" not "utilize" or "leverage"; "show" not "showcase"; "important" not "crucial" or "pivotal"; "improve" not "enhance"; "also" not "additionally"; "test" not "testament".
- Cut adverbs or use a stronger verb. Give the number when there is one.
- One name per thing. Repeat it instead of cycling synonyms.
- Avoid hype vocabulary: seamless, robust, powerful, effortless, revolutionary, cutting-edge, game-changing.
- Avoid abstract metaphor nouns and figurative verbs. Say the concrete action or object. Examples to replace when no technical meaning applies: substrate, wedge, vector, nexus, primitive, surface, scaffolding, paradigm, ratchet, north star, flywheel.
- Say what it does, not how it feels. If a sentence could sit unchanged in another project's docs, make it specific or delete it.

## Structure

- Say "is" or "has" directly. Do not write "not just X but Y"; state the point.
- Do not force ideas into threes. Use the number of items that exist.
- Do not write "from X to Y" unless X and Y are on a real scale.
- One idea per sentence. Split a sentence the reader has to reread.
- Write complete sentences with articles and verbs. Spell out an abbreviation the first time unless it is a code identifier or established product name.
- Use active voice and name the actor unless the actor is unknown or does not matter.
- Keep at most one hedge such as "may". Do not stack "could potentially possibly".
- Use sentence case headings.
- Use straight quotes. Do not use em dashes, en dashes or a hyphen as a sentence connector; use a period, comma or colon.
- Use a colon before a list or example, not mid-sentence as a connector.
- Do not bold every name, acronym or term. Do not write a bold label and colon that restates the line.
- No decorative emoji. No parentheses standing in for a dash.

## Examples

Before:

> This change additionally enhances the streaming experience, ensuring that users are not just seeing faster updates, but a seamless and robust interface that truly showcases the power of handwritten code.

After:

> Streaming replies now arrive in smaller pieces. Long paragraphs and code appear as they are written instead of all at once.

Before:

> It is important to note that this fix addresses an issue where a streamed reply could be lost in certain edge cases.

After:

> A stream that ends before its text is complete now shows an error. Before, it could leave an empty reply.

## Finish

Keep every fact, link, command, path, number and caveat. If removing a pattern would require adding something you do not know, leave the sentence and report it.
