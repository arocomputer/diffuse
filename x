#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly

usage() {
    cat <<'USAGE'
Usage: ./x <command>

  setup            fetch Go modules, install locked Bun dependencies and the
                   pre-commit and pre-push hooks
  check            run everything below that gates a change: go, then services
  go               check format, docs, modules, vet, race tests, native packaging
                   and the built CLI; needs no Bun
  services         check types and run the GitHub App endpoint tests with Bun
  test [args]      race-enabled go test (default ./... including release tools)
  manifest         build the SBOM and checksums for VERSION in dist
  package          verify release archives and test the SBOM generator offline
  browser          test review, Chromium recording and replay with local fixtures
  smoke            exercise the built CLI on a disposable repository
  format [--check] format Go sources or check them without writing
  docs             check Markdown links, toolchain pins, licenses and source layout
  lint             check formatting, modules, vet, unused Go, workflows and shell
  unused           check unused Go symbols, assignments and unreachable functions
  shell            check standalone shell scripts
  workflows        lint GitHub Actions and shell scripts
  security         scan Go advisories, source and Git history
  audit            run workflows and security using installed tools
  providers        refresh the provider table from models.dev (network)
  help             show this list

Run ./x setup once per checkout. With no command, ./x runs check.
USAGE
}

need_go() {
    want=$(cat .go-version)
    have=$(go env GOVERSION 2>/dev/null | sed 's/^go//')
    if [ "$have" != "$want" ]; then
        echo "Go $want is required (found ${have:-none}). Install it from https://go.dev/dl/" >&2
        exit 1
    fi
}

need_bun() {
    want=$(cat .bun-version)
    if [ "$(bun --version)" != "$want" ]; then
        echo "Install Bun $want to work on Diffuse." >&2
        exit 1
    fi
}

# Hooks are installed per clone, so say when a check runs without them.
hooks_hint() {
    [ -n "${CI-}" ] || [ "$(git config core.hooksPath 2> /dev/null)" = .githooks ] ||
        echo "x: this clone's Git hooks aren't installed; run ./x setup." >&2
}

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    help|-h|--help) usage; exit 0 ;;
    test) ;;
    format)
        if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != --check ]; }; then usage >&2; exit 2; fi
        ;;
    browser|setup|check|go|services|lint|unused|shell|docs|smoke|audit|security|workflows|providers|manifest|package)
        [ "$#" -eq 0 ] || { usage >&2; exit 2; }
        ;;
    *) usage >&2; exit 2 ;;
esac

case "$command" in
    shell) exec shellcheck x scripts/*/*.sh .githooks/pre-commit .githooks/pre-push ;;
    workflows)
        actionlint -shellcheck=shellcheck
        exec ./x shell ;;
    setup) need_bun ;;
    services)
        if [ ! -x node_modules/.bin/tsc ]; then
            echo 'Run ./x setup to install the endpoint dependencies.' >&2
            exit 1
        fi
        ./node_modules/.bin/tsc
        exec bun --no-env-file test ./src/services ;;
esac
need_go

case "$command" in
    setup)
        go mod download
        bun install --frozen-lockfile --ignore-scripts
        git config core.hooksPath .githooks
        ;;
    check)
        hooks_hint
        ./x go
        ./x services
        ;;
    go)
        ./x format --check
        ./x docs
        go mod tidy -diff
        go mod verify
        go vet ./...
        # The line above already ran every vet check.
        ./x test -vet=off
        ./x smoke
        ;;
    unused)
        go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 -checks U1000,SA4006 ./...
        dead=$(go run golang.org/x/tools/cmd/deadcode@v0.54.0 ./...)
        if [ -n "$dead" ]; then
            printf '%s\n' "$dead" >&2
            exit 1
        fi
        ;;
    lint)
        ./x format --check
        go mod tidy -diff
        go vet ./...
        ./x unused
        ./x workflows
        ;;
    docs) go run ./scripts/check ;;
    test)
        case "${1:-}" in "" | -*) set -- ./... "$@" ;; esac
        go test -race -count=1 "$@"
        ;;
    format)
        set -- "$@" main.go src scripts
        if [ "$1" = --check ]; then
            shift
            files=$(gofmt -l "$@")
            if [ -n "$files" ]; then
                printf 'Run ./x format to format:\n%s\n' "$files" >&2
                exit 1
            fi
        else
            gofmt -w "$@"
        fi
        ;;
    manifest) sh scripts/release/manifest.sh ;;
    package) go test -count=1 ./scripts/release/... ;;
    smoke|browser)
        binary=$(mktemp -d "${TMPDIR:-/tmp}/diffuse-smoke-bin.XXXXXX")
        trap 'rm -rf "$binary"' 0
        go build -o "$binary/diffuse" .
        if [ "$command" = browser ]; then
            DIFFUSE_TEST_BINARY="$binary/diffuse" go test -count=1 -tags browser -run '^TestRecordedBrowserReview$' ./src/cli/review
            exit 0
        fi
        env -i PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
            GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
            /bin/sh scripts/smoke/smoke.sh "$binary/diffuse"
        ;;
    providers) go run ./scripts/providers ;;
    security)
        govulncheck ./...
        gitleaks dir . --config .gitleaks.toml --redact --no-banner
        gitleaks git . --log-opts=HEAD --config .gitleaks.toml --redact --no-banner
        ;;
    audit)
        ./x workflows
        ./x security
        ;;
esac
