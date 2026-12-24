---
name: release
description: Use when changing Diffuse's changelog or preparing a release, or when asked which version to release.
---

# Releasing Diffuse

Read `docs/contributing/development.md` and the comment at the top of `CHANGELOG.md` before editing.

## Changelog

- Add each change under `## Unreleased` in the `### New`, `### Improved` or `### Fixed` list. The first line is the release title; a short paragraph may follow.
- A release with a lot in it opens with `### Highlights`: up to four items, each `**Short title.** One or two sentences.`, not repeated in the lists below.
- Keep a bullet to one sentence where you can. Give it at most one link, at its end, and only when the reader needs the page to act. Link each page once per release.
- Start a breaking change with `**Breaking:**`. Leave out empty headings. The site rejects other formats.

## Release

Never choose a version, run the release workflow or merge its pull request on your own. Ask the owner which version to release and wait for their go-ahead. Merging the pull request the release workflow opens is the release. Never push a release tag or publish by hand.
