#!/bin/sh
# Diffuse's one front door for development: the same commands run locally and in CI.
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly

usage() {
    cat <<'USAGE'
Usage: ./x <command>

  worker           rebuild the embedded OpenAI Responses worker with Bun
  check            everything CI runs on each platform: format, docs and licenses,
                   module tidiness, vet, race-enabled tests and native archive verification
  test [args]      race-enabled tests; args go to `go test` and default to all packages,
                   including release tools
                   e.g. ./x test ./src/cli/manage -run Setup   or   ./x test -run Setup
  package-check    verify release archives and test the SBOM generator (offline)
  smoke            build the program and exercise it on a disposable repository
  fmt [--check]    format Go code, or only check it
  lint             format, module tidiness, vet, workflow and shell lint
  docs             Markdown links, the Go version pin and dependency licenses
  providers        regenerate src/store/config/table.go from the models.dev catalogue
                   (needs network; run when releasing)
  evals [flags]    score the configured reviewer against labelled cases; sends their source to the
                   provider, so it is never part of `check`
  audit            advisory, secret, workflow and shell scans (needs govulncheck,
                   gitleaks, actionlint and shellcheck on PATH)
  help             this message
USAGE
}

# Fail early and plainly when the toolchain is wrong. GOTOOLCHAIN=local would
# otherwise surface a confusing "requires go >= ..." error from deep inside a build.
need_go() {
    want=$(tr -d '[:space:]' < .go-version)
    have=$(go env GOVERSION 2>/dev/null | sed 's/^go//') || have=
    if [ "$have" != "$want" ]; then
        echo "Go $want is required (found ${have:-none}). Install it from https://go.dev/dl/" >&2
        exit 1
    fi
}

check_format() {
    files=$(gofmt -l src scripts evals .github/release)
    if [ -n "$files" ]; then
        printf 'Run ./x fmt to format:\n%s\n' "$files" >&2
        return 1
    fi
}

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    help|-h|--help) usage; exit 0 ;;
    test|evals) ;;
    fmt)
        if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != --check ]; }; then
            usage >&2; exit 2
        fi
        ;;
    check|lint|docs|smoke|audit|providers|worker|package-check)
        [ "$#" -eq 0 ] || { usage >&2; exit 2; }
        ;;
    *) usage >&2; exit 2 ;;
esac
[ "$command" = audit ] || need_go

case "$command" in
    worker) bun build src/agents/diffuse/worker.ts --target=bun --outfile src/agents/diffuse/worker.js ;;
    check)
        check_format
        if [ "$(bun --version)" != "$(cat .bun-version)" ]; then
            echo "Install Bun $(cat .bun-version) to verify the embedded worker" >&2
            exit 1
        fi
        ./node_modules/.bin/tsc
        bun -e '
          const pkg = await Bun.file("node_modules/@arocomputer/ai/package.json").json()
          if (pkg.license !== "Apache-2.0" || pkg.version !== "0.1.0" || Object.keys(pkg.dependencies ?? {}).length)
            throw Error("Review AI dependencies, NOTICE and the SBOM before upgrading")
        '
        cmp LICENSE node_modules/@arocomputer/ai/LICENSE
        tail -n "$(wc -l < node_modules/@arocomputer/ai/NOTICE | tr -d ' ')" NOTICE | cmp - node_modules/@arocomputer/ai/NOTICE
        if ! bun build src/agents/diffuse/worker.ts --target=bun | cmp - src/agents/diffuse/worker.js; then
            echo "Embedded worker is stale. Run ./x worker" >&2
            exit 1
        fi
        go run ./scripts/check
        go mod tidy -diff
        go mod verify
        go vet ./... ./.github/release/...
        go test -race -count=1 ./... ./.github/release/...
        ;;
    lint)
        check_format
        go mod tidy -diff
        go vet ./... ./.github/release/...
        actionlint -shellcheck=shellcheck
        shellcheck x scripts/smoke/smoke.sh .github/release/*.sh
        ;;
    docs) go run ./scripts/check ;;
    test)
        case "${1:-}" in "" | -*) set -- ./... ./.github/release/... "$@" ;; esac
        go test -race -count=1 "$@"
        ;;
    fmt)
        if [ "$#" -eq 1 ]; then check_format; else gofmt -w src scripts evals .github/release; fi
        ;;
    package-check)
        go test -count=1 ./.github/release/...
        ;;
    smoke)
        binary=$(mktemp -d "${TMPDIR:-/tmp}/diffuse-smoke-bin.XXXXXX")
        trap 'rm -rf "$binary"' 0
        go build -trimpath -o "$binary/diffuse" .
        env -i PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
            GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
            /bin/sh scripts/smoke/smoke.sh "$binary/diffuse"
        ;;
    evals) go run ./scripts/evals "$@" ;;
    providers) go run ./scripts/providers ;;
    audit)
        for tool in govulncheck actionlint shellcheck gitleaks; do
            command -v "$tool" >/dev/null 2>&1 || {
                echo "$tool is required; see docs/development.md for audit tools." >&2
                exit 1
            }
        done
        govulncheck ./... ./.github/release/sbom
        actionlint -shellcheck=shellcheck
        shellcheck x scripts/smoke/smoke.sh .github/release/*.sh
        gitleaks dir . --config .gitleaks.toml --redact --no-banner
        gitleaks git . --log-opts=HEAD --config .gitleaks.toml --redact --no-banner
        ;;
esac
