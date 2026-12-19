# Diffuse releases

<!--
Each release is a `## v0.MINOR.PATCH · YYYY-MM-DD` section, newest first; changes land under
`## Unreleased` until `scripts/release/release.sh` names the release. Inside a section:

- the first line is the release's title, a few words;
- an optional paragraph after it says what the release is about;
- `### New`, `### Improved` and `### Fixed` list its changes, one bullet each, in that order,
  leaving out any heading with nothing under it.

The section becomes the GitHub release's notes, and aro.computer/diffuse/changelog shows it with
each heading's colour, so keep to this shape.
-->

## Unreleased

The first release

Diffuse reviews your code with a model you choose. It follows a change into the code that depends
on it and reports what breaks, on the line that caused it. It only reads your code, and it sends no
telemetry.

### New

- Review the commits on your branch with `diffuse review`, or uncommitted edits with `--working`.
- See which files would be sent, what is held back and where it would go with `--dry-run`, before
  anything leaves your machine.
- Get findings that quote the changed line exactly. Diffuse refuses a quote that doesn't match, and
  a review is complete only once every changed line it could send has been read.
- Use your ChatGPT plan, an API key, OpenCode, a local model in Ollama or LM Studio, or your own
  Chat Completions endpoint.
- Hold back `.env` files, private keys, credential files and agent configuration by default.
- Tell the reviewer about your project in `.diffuse/rules.md`. It's read from the base branch, so a
  pull request can't rewrite the rules for its own review.
- Add personal rules, and say why a finding was right or wrong with `diffuse review feedback`.
- Check whether a fix worked with `--recheck`, and have a fresh session challenge new findings with
  `--verify`.
- Choose stronger models for risky changes with `--level`, or let Diffuse pick by path and size.
- Reopen earlier reviews with `diffuse review show`, as text, Markdown or JSON.
- Review pull requests from your own machine with `diffuse up`, or from GitHub Actions with
  `--publish`. Diffuse keeps one summary up to date, comments once on each finding and checks
  earlier findings again after a push. Reviewing from your own machine is limited to one GitHub
  installation for now.
- Let the reviewer reproduce a UI bug on a local test site with `--site`, and keep the recording.
