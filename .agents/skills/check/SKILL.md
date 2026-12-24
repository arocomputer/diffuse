---
name: check
description: Run Diffuse's checks and fix what they find.
disable-model-invocation: true
---

# Checks

Run `./x check` from the repository root; it runs `./x go` then `./x services`. Fix failures starting with the narrowest stage: `./x fmt`, `./x docs`, `go test -race ./<package>`, `./x go`, `./x services`, then `./x smoke`. Run `./x package-check` for release archive changes and `./x audit` when audit tools are installed.

Keep each fix focused on the failure. Rerun every stage that failed and report what passed, what was skipped and any missing tool.
