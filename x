#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly

usage() {
    cat <<'USAGE'
Usage: ./x <command>

  setup            fetch Go modules, install locked Bun dependencies and the
                   pre-commit and pre-push hooks (Husky)
  check            run the platform suite: format, worker, docs, modules,
                   vet, race tests, native packaging and CLI smoke test
  worker [--check] rebuild the embedded worker, or verify types, license and bundle
  test [args]      race-enabled go test (default ./... including release tools)
  manifest         build the SBOM and checksums for VERSION in dist
  package-check    verify release archives and test the SBOM generator offline
  browser          test review, Chromium recording and replay with local fixtures
  smoke            exercise the built CLI on a disposable repository
  fmt [--check]    format Go sources or check them without writing
  docs             check Markdown links, toolchain pins, licenses and source layout
  lint             check formatting, modules, vet, unused Go, workflows and shell
  unused           check unused Go symbols, assignments and unreachable functions
  shell            check standalone shell scripts
  workflows        lint GitHub Actions and shell scripts
  security         scan Go advisories, source and Git history
  audit            run workflows and security using installed tools
  providers        refresh the provider table from models.dev (network)
  evals [flags]    send labelled cases' admitted source to the configured provider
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

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    help|-h|--help) usage; exit 0 ;;
    test|evals) ;;
    fmt|worker)
        if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != --check ]; }; then usage >&2; exit 2; fi
        ;;
    browser|setup|check|lint|unused|shell|docs|smoke|audit|security|workflows|providers|manifest|package-check)
        [ "$#" -eq 0 ] || { usage >&2; exit 2; }
        ;;
    *) usage >&2; exit 2 ;;
esac

case "$command" in
    shell) exec shellcheck x scripts/*/*.sh .husky/pre-commit .husky/pre-push ;;
    workflows)
        actionlint -shellcheck=shellcheck
        exec ./x shell ;;
    worker|setup) need_bun ;;
esac
need_go

case "$command" in
    setup)
        go mod download
        bun install --frozen-lockfile --ignore-scripts
        bun --no-install --no-env-file ./node_modules/husky/bin.js
        ;;
    check)
        ./x fmt --check
        ./x worker --check
        ./x docs
        go mod tidy -diff
        go mod verify
        go vet ./...
        ./x test
        ./x smoke
        ;;
    worker)
        if [ "$#" -eq 0 ]; then
            bun build src/harness/worker.ts --target=bun --outfile src/harness/worker.js
        else
            sh scripts/check/worker.sh
        fi
        ;;
    unused)
        # evals/ contains source snapshots with deliberately unused and defective code.
        set -- . ./src/... ./scripts/...
        go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 -checks U1000,SA4006 "$@"
        dead=$(go run golang.org/x/tools/cmd/deadcode@v0.54.0 "$@")
        if [ -n "$dead" ]; then
            printf '%s\n' "$dead" >&2
            exit 1
        fi
        ;;
    lint)
        ./x fmt --check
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
    fmt)
        set -- "$@" main.go src scripts evals
        if [ "$1" = --check ]; then
            shift
            files=$(gofmt -l "$@")
            if [ -n "$files" ]; then
                printf 'Run ./x fmt to format:\n%s\n' "$files" >&2
                exit 1
            fi
        else
            gofmt -w "$@"
        fi
        ;;
    manifest) sh scripts/release/manifest.sh ;;
    package-check) go test -count=1 ./scripts/release/... ;;
    smoke|browser)
        binary=$(mktemp -d "${TMPDIR:-/tmp}/diffuse-smoke-bin.XXXXXX")
        trap 'rm -rf "$binary"' 0
        go build -trimpath -o "$binary/diffuse" .
        if [ "$command" = browser ]; then
            DIFFUSE_TEST_BINARY="$binary/diffuse" go test -count=1 -tags browser -run '^TestRecordedBrowserReview$' ./src/cli/review
            exit 0
        fi
        env -i PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
            GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
            /bin/sh scripts/smoke/smoke.sh "$binary/diffuse"
        ;;
    evals) go run ./scripts/evals "$@" ;;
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
