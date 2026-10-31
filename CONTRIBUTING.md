# Contributing to Diffuse v2

V2 is under active development. It captures local changes; it does not yet run
reviews. The intended product and delivery sequence are in [the plan](docs/plan.md).
The [documentation index](docs/README.md) distinguishes implemented and proposed work.

**Licensing is pending.** Defer external code contributions and v1 code ports
until the maintainer selects a license and confirms reuse rights. Bug reports
and design discussion are welcome. Required notices on existing code remain.
Direct licensing/reuse questions to **legal@aro.computer** and general inquiries
to **contact@aro.computer**. Report vulnerabilities only through the private
security channel described below.

## Set up a development checkout

The default repository branch is `v1`; explicitly base new v2 work on `v2`:

```sh
git clone --branch v2 https://github.com/arocomputer/diffuse.git
cd diffuse
git switch -c feat/short-description
./x check
./x build
```

Private repository access is required while the repository is private. Install
the Go patch release in `go.mod` (also `.go-version`), Git, and a C compiler.
Linux amd64/arm64 are the CI reference platforms. Docker is optional for native
development but required for container checks. No provider account, database,
`.env`, or paid subscription is needed to build and run the offline suite.
See [development](docs/development.md) for commands and audit-tool setup.

## Choosing and implementing a change

- Keep work focused on a concrete review workflow or failure mode. Discuss major
  architecture, dependency and command-surface changes before implementing them.
- Put CLI wiring in `src/cli`, deterministic contracts in `src/core`, and local
  capture/I/O in `src/workspace`. Planned packages are not an invitation to build
  an unused general framework. See [architecture](docs/architecture.md).
- Prefer simple lowercase filenames such as `capture.go`, `report.go`, `git.go`
  and matching `_test.go` files. Descriptive camelCase/PascalCase identifiers
  remain idiomatic Go; clarity matters more than forcing every name to one word.
- Keep tests next to the behavior. Use local synthetic repositories, fixed
  inputs and explicit expectations; never use an operator checkout as a fixture.
- Tests should protect a meaningful behavior, not a historical implementation
  detail. Add regression cases for a fixed bug; do not turn every helper into
  a separate test just to increase counts.
- For a v1-inspired change, identify relevant source/test paths in the PR and
  explain intentional departures. Do not import its implementation or schema
  wholesale. See [PORTING.md](PORTING.md).
- Document exported contracts and limitations. Product plans must read as
  Diffuse proposals, without competitor comparisons or implied shipped features.

## Validate and submit

```sh
./x check
./x build
./x smoke       # built CLI, disposable local Git input; no Docker/model
./x audit       # additional installed tools; uses advisory network access
./x container   # packaging/process/filesystem/native-dependency changes
```

`./x fmt` writes Go formatting; `./x fmt --check` is read-only. `./x check` does
not rewrite source. All new documentation file links and toolchain pins are
checked by `./x docs`, which is included in check. See [testing](docs/testing.md)
for what the checks do and do not prove.

Open a focused PR targeting **`v2`**, not the default `v1`. Use a conventional
title such as `fix: reject ambiguous capture inputs`. State the problem, solution,
validation, and known limitations. Link the issue when there is one. Explain
checks you could not run; a green unit suite is not a container/integration pass.

Branch protection requires PRs and the `v2-ci` gate, up-to-date branches, resolved
conversations, and linear history. Do not use admin bypasses, force pushes, or
direct pushes to protected branches. Maintainers should stage only their own
explicit paths and must not commit on someone's behalf without authorization.

## Reporting problems

Include the revision, OS/architecture, command, minimal synthetic reproduction,
and sanitized output. **Do not attach `.env`, credentials, complete capture
manifests, private code, or evaluation answers without reviewing them.** Capture
manifests contain source excerpts. Use [the security policy](SECURITY.md) for
vulnerabilities, not a public issue.
