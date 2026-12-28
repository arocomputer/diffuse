# Diffuse releases

<!--
Each release is a `## v0.MINOR.PATCH · YYYY-MM-DD` section, newest first; changes land under
`## Unreleased` until the release's pull request names the version. Inside a section:

- the first line is the release's title, a few words;
- an optional paragraph after it says what the release is about;
- a release with a lot in it opens with `### Highlights`: up to four new or improved things, each
  `**Short title.** One or two sentences.`, and not repeated in the lists below;
- `### New`, `### Improved` and `### Fixed` list its changes, one bullet each, in that order,
  leaving out any heading with nothing under it;
- a bullet is one sentence where it can be. It has at most one link, at its end, and only when
  the reader needs the page to act. Link each page once per release;
- put in backticks only what the reader types or looks up, such as a command or a setting;
- start a change that breaks someone's setup with `**Breaking:**`, exactly so.

The section becomes the GitHub release's notes, and aro.computer/diffuse/changelog shows it once
it's released; Unreleased stays here. The page shows the highlights, or New when there are
none, and folds the other lists behind their counts. It always shows breaking changes, and it
rejects any other shape.
-->

## Unreleased

### Improved

- Reviews and dry runs of changes with many files start sooner.
- `diffuse history` opens faster in checkouts with many saved reviews.

## v0.1.1 · 2026-12-20

Shorter follow-up reviews

Follow-up reviews on GitHub list each earlier finding once with its location. They explain only the
ones that aren't fixed.

### Highlights

- **Review with Claude Code.** Run `diffuse login claude` to use the account it's signed in to. It
  works for reviews you start yourself, and Claude can use only Diffuse's review tools.
- **No more Bun.** Git is the only other program to install, and a review starts without launching a
  second one.
- **More room to think.** Reviews have ten minutes to finish by default instead of five, and hosted
  models can write longer replies. Change the limit with `diffuse settings`.

### Improved

- Changing agent instructions such as `CLAUDE.md` no longer makes a review partial when everything
  else was read. They're still never sent, and the review lists them as withheld.

### Fixed

- Gemini gets its own reasoning signatures back with each tool result, so it can continue its earlier
  thinking instead of starting over.
- A provider that goes silent no longer uses up the whole review. Diffuse tries again.
- One reply cut off for length no longer ends the review. Diffuse asks again, once.
- When a change is too long for the model, the error says so instead of `HTTP 400`.
- A saved review is reused only while the code that produced it is the same. Changes to the review
  loop and tools now count, and comments don't.

## v0.1.0 · 2026-12-19

The first release

Diffuse reviews your code with a model you choose. It follows a change into the code that depends
on it and reports what breaks, on the line that caused it. It only reads your code, and it sends no
telemetry.

### Highlights

- **Findings quote your code.** Each one quotes the changed line exactly, and Diffuse refuses a
  quote that doesn't match. A review is complete only once every changed line it could send has
  been read.
- **You see what leaves your machine.** `--dry-run` shows what is in the review, what is held back
  and where it would go. `.env` files, private keys, credential files and agent configuration are
  held back by default.
- **Use the model you have.** Connect your ChatGPT plan, an API key, OpenCode, a local model in
  Ollama or LM Studio, or your own Chat Completions endpoint.
- **Review pull requests too.** Run `diffuse up` to review them from your own machine, or add
  `--publish` in GitHub Actions.

### New

- Review the commits on your branch with `diffuse review`, or uncommitted edits with `--working`.
- Guide reviews with `.diffuse/AGENTS.md`, exclude paths with `.diffuse/config.json` and
  point to relevant contracts in `.diffuse/files.json`. Diffuse reads them from the base revision.
- Follow likely callers and consumers in Go, TypeScript, JavaScript and Python. Approve
  related local repositories for a specific checkout and model when a change crosses projects.
- Add personal rules, and say why a finding was right or wrong with `diffuse feedback`.
- Check whether a fix worked with `diffuse recheck`, and have a fresh session challenge new findings with
  `--verify`.
- Choose stronger models for risky changes with `--level`, or let Diffuse pick by path and size.
- Browse local and GitHub reviews with `diffuse history`. Open a finding to see the
  changed lines. Export a saved result as Markdown or JSON with `diffuse review show`.
- Configure favorites, review models and verification in `~/.diffuse/config.json`.
- On a pull request, Diffuse keeps one summary up to date, comments once on each finding and checks
  earlier findings again after a push. Reviewing from your own machine is limited to one GitHub
  installation for now.
- Let the reviewer reproduce a UI bug on a local test site with `--site`, and keep the recording.
