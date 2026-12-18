# Contributing to Diffuse v2

V2 is under active development. See the [README](README.md) for what exists and what
does not, and [development](docs/development.md) for the build, test and release process.

**License.** Diffuse is licensed under the [Apache License 2.0](LICENSE). By submitting
a contribution you agree it is licensed under those terms (Apache-2.0 section 5), and
you certify the [Developer Certificate of Origin](https://developercertificate.org/):
sign off every commit with `git commit -s`, which adds a `Signed-off-by:` line with
your real name and email. CI checks every commit in a pull request for it. Do not contribute code you did not write or are not allowed
to license this way, and do not copy or translate code from the `v1` branch, which has
a different license. Direct licensing questions to **legal@aro.computer** and general
inquiries to **contact@aro.computer**. Report vulnerabilities only through the private
security channel described below.

## Set up a development checkout

`main` is the default branch (`v1` is a preserved snapshot). Clone it:

```sh
git clone --branch main https://github.com/arocomputer/diffuse.git
cd diffuse
git switch -c feat/short-description
./x setup
./x check
go build .
```

Private repository access is required while the repository is private. Install
the Go patch release in `go.mod` (also `.go-version`), Bun from `.bun-version`, Git
and a C compiler before running `./x setup`.
CI runs on Linux amd64, Linux arm64 and macOS (Apple silicon). No provider account,
`.env`, or paid subscription is needed to build and run the offline suite.
See [development](docs/development.md) for commands and audit-tool setup.

## Choosing and implementing a change

- Keep work focused on a concrete review workflow or failure mode. Discuss major
  architecture, dependency and command-surface changes before implementing them.
- Put CLI wiring in `src/cli`, deterministic contracts in `src/engine/report` and local
  capture/I/O in `src/engine/capture`; [src](src/README.md) maps the packages and what
  may import what. Planned packages are not an invitation to build an unused general
  framework. See [how it works](docs/how-it-works.md).
- Name Go files one lowercase word, such as `capture.go`, `report.go`, `select.go`, with
  matching `_test.go` files; the folder says what a prefix used to. Descriptive
  camelCase/PascalCase identifiers remain idiomatic Go; clarity matters more than
  forcing every name to one word.
- Keep tests next to the behavior. Use local synthetic repositories, fixed
  inputs and explicit expectations; never use an operator checkout as a fixture.
- Tests should protect a meaningful behavior, not a historical implementation
  detail. Add regression cases for a fixed bug; do not turn every helper into
  a separate test just to increase counts.
- v2 is written fresh. Do not copy or translate v1 code, schema or tests: v1 is a
  historical snapshot on the `v1` branch under a different license.
- Document exported contracts and limitations. Product plans must read as
  Diffuse proposals, without competitor comparisons or implied shipped features.

## Validate and submit

```sh
./x check
./x unused      # downloads pinned Go analyzers on first use
go build .
./x audit       # additional installed tools; uses advisory network access
```

`./x fmt` writes Go formatting; `./x fmt --check` is read-only. `./x check` does
not rewrite source. All new documentation file links and toolchain pins are
checked by `./x docs`, which is included in check. See [development](docs/development.md)
for what the checks do and do not prove.

Open a focused PR targeting **`main`**. Use a conventional
title such as `fix: reject ambiguous capture inputs`. State the problem, solution,
validation, and known limitations. Link the issue when there is one. Explain
checks you could not run; a green unit suite is not a real review.

The [main ruleset](.github/rulesets/main.json) requires PRs, [all three required checks](docs/development.md#ci),
up-to-date branches, resolved
conversations, and linear history. Do not use admin bypasses, force pushes, or
direct pushes to protected branches. Maintainers should stage only their own
explicit paths and must not commit on someone's behalf without authorization.

## Reporting problems

Include the revision, OS/architecture, command, minimal synthetic reproduction,
and sanitized output. **Do not attach `.env`, credentials, complete capture
manifests, private code, or evaluation answers without reviewing them.** Capture
manifests contain source excerpts. Use [the security policy](SECURITY.md) for
vulnerabilities, not a public issue.
