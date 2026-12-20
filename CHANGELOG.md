# Diffuse releases

<!--
Each release is a `## v0.MINOR.PATCH · YYYY-MM-DD` section, newest first; changes land under
`## Unreleased` until the release's pull request names the version. Inside a section:

- the first line is the release's title, a few words;
- an optional paragraph after it says what the release is about;
- `### New`, `### Improved` and `### Fixed` list its changes, one bullet each, in that order,
  leaving out any heading with nothing under it;
- a bullet is one sentence where it can be. It has at most one link, at its end, and only when
  the reader needs the page to act. Link each page once per release;
- put in backticks only what the reader types or looks up, such as a command or a setting;
- start a change that breaks someone's setup with `**Breaking:**`, exactly so.

The section becomes the GitHub release's notes, and aro.computer/diffuse/changelog shows it once
it's released; Unreleased stays here. The page folds Improved and Fixed behind their counts but
always shows breaking changes, and it rejects any other shape.
-->

## Unreleased

Shorter follow-up reviews

### New

- Review with Claude Code and the account it's signed in to. Run `diffuse login claude`. It works
  for reviews you start yourself, and Claude can use only Diffuse's review tools.

### Improved

- Reviews no longer need Bun. Git is the only other program to install, and a review starts without
  launching a second one.
- Reviews now have ten minutes to finish by default instead of five, for models that think longer.
  Change it with `diffuse settings`.
- Hosted models can write longer replies, so ones that think a lot get cut off less often.
- Changing agent instructions such as `CLAUDE.md` no longer makes a review partial when everything
  else was read. They're still never sent, and the review lists them as withheld.
- Follow-up reviews on GitHub list each earlier finding once with its location. They explain only the ones that aren't fixed.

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

### New

- Review the commits on your branch with `diffuse review`, or uncommitted edits with `--working`.
- See what is in the review, what is held back and where it would go with `--dry-run`, before
  anything leaves your machine.
- Get findings that quote the changed line exactly. Diffuse refuses a quote that doesn't match, and
  a review is complete only once every changed line it could send has been read.
- Use your ChatGPT plan, an API key, OpenCode, a local model in Ollama or LM Studio, or your own
  Chat Completions endpoint.
- Hold back `.env` files, private keys, credential files and agent configuration by default.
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
- Review pull requests from your own machine with `diffuse up`, or from GitHub Actions with
  `--publish`. Diffuse keeps one summary up to date, comments once on each finding and checks
  earlier findings again after a push. Reviewing from your own machine is limited to one GitHub
  installation for now.
- Let the reviewer reproduce a UI bug on a local test site with `--site`, and keep the recording.
