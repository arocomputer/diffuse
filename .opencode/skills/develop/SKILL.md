---
name: develop
description: Use when running, debugging or changing Diffuse: capture, review harness, providers, CLI, runner, publishing or the GitHub App Worker.
---

# Developing Diffuse

Read `AGENTS.md`, `src/README.md` and the relevant guide under `docs/contributing/` first. Keep application code under `src/`, CLI code in `src/cli/`, and `main.go` only calling the CLI so `go install` names the program `diffuse`.

## Rules

- Keep solutions small. Do not add dependencies, services, configuration layers, an SDK or public extension contracts without a concrete need. Dependencies must be under an allowed permissive license.
- Keep the report contract in `engine/report` independent of I/O and provider types. Capture, Git and filesystem work belongs in `engine/capture`. The import rules live in `scripts/check/main.go` and `./x docs` enforces them.
- Introduce packages and interfaces for concrete responsibilities, not speculative frameworks. Use short lowercase one-word Go filenames with matching `_test.go` names.
- Never copy or translate v1 code, schema or tests; v1 is a preserved snapshot under a different license.
- Keep capture, disclosure, credential and sandbox boundaries visible. Never execute repository hooks, filters, plugins or build scripts to inspect source.
- Document public contracts and non-obvious constraints. Omit comments that restate clear code, and update affected docs alongside code.
- Keep workflow actions pinned by commit SHA. Local checks and CI use the same `./x` commands.

## Commands

```sh
./x setup
./x check
./x go
./x services
./x test ./src/cli/manage -run Setup
./x fmt
./x docs
./x smoke
./x package-check
./x audit
```

Report the focused commands you ran and any check or tool you skipped.
