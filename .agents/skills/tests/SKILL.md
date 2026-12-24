---
name: tests
description: Use when writing, fixing or reviewing tests in Diffuse, including harness, capture, CLI, publishing, service and golden-file tests.
---

# Diffuse's tests

Tests sit beside the code. Use local synthetic Git repositories, fixed inputs and explicit expectations; never use an operator checkout as a fixture.

## Rules

- Unit tests use no network, database, provider account or model calls. Keep expected answers out of the reviewing agent's prompt and workspace.
- Add regressions for fixed bugs. Protect meaningful behavior, not historical implementation details, and do not turn every helper into its own test.
- Golden files live in a `testdata` directory beside the renderer. After an intended output change, run `go test ./src/cli/review ./src/publish/github -update` and review the diff.
- Use `./x test` for race-enabled Go tests, `./x smoke` for the built CLI on disposable input, and `./x browser` for recorded browser review when browser setup is available.
- Keep expected answers and sensitive source out of logs and fixtures. Report the focused tests you ran and any check or tool you skipped.
