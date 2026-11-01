#!/bin/sh
# Keep local development and CI on the same read-only checks and build commands.
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly

usage() {
    echo 'usage: ./x [check|docs|lint|test|integration|fmt [--check]|build|smoke|evals|audit|container|help]' >&2
    echo 'test forwards arguments to go test, evals to the evaluation tool; other commands reject extra arguments.' >&2
}

check_format() {
    files=$(gofmt -l src scripts)
    if [ -n "$files" ]; then
        printf 'Run ./x fmt to format:\n%s\n' "$files" >&2
        return 1
    fi
}

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    test|evals) ;;
    fmt)
        if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != --check ]; }; then
            usage; exit 2
        fi
        ;;
    *) [ "$#" -eq 0 ] || { usage; exit 2; } ;;
esac

case "$command" in
    check)
        check_format
        go run ./scripts
        go mod tidy -diff
        go mod verify
        go vet ./...
        go test -race -count=1 ./...
        ;;
    lint)
        check_format
        go mod tidy -diff
        go vet ./...
        ;;
    docs) go run ./scripts ;;
    audit)
        for tool in govulncheck actionlint shellcheck gitleaks; do
            command -v "$tool" >/dev/null 2>&1 || {
                echo "$tool is required; see docs/development.md for audit tools." >&2
                exit 1
            }
        done
        govulncheck ./...
        actionlint -shellcheck=shellcheck
        shellcheck x scripts/smoke.sh scripts/integration.sh
        gitleaks dir . --config .gitleaks.toml --redact --no-banner
        gitleaks git . --log-opts=HEAD --config .gitleaks.toml --redact --no-banner
        ;;
    test) go test -race -count=1 ./... "$@" ;;
    integration)
        native=0
        if [ -n "${DIFFUSE_TEST_PG_BINDIR:-}" ] || [ -x /usr/lib/postgresql/17/bin/initdb ]; then
            native=1
        elif command -v pg_config >/dev/null 2>&1; then
            case $(pg_config --version) in *'PostgreSQL 17.'*) native=1 ;; esac
        fi
        if [ "$native" -eq 1 ]; then
            /bin/sh scripts/integration.sh
        else
            command -v docker >/dev/null 2>&1 || {
                echo 'PostgreSQL 17 binaries or Docker are required for integration tests.' >&2; exit 1
            }
            docker build --target integration --tag diffuse:v2-integration .
            docker run --rm --read-only --network none --cap-drop ALL \
                --security-opt no-new-privileges:true \
                --tmpfs /tmp:rw,noexec,nosuid,nodev,size=256m,uid=10001,gid=10001 \
                diffuse:v2-integration
        fi
        ;;
    fmt)
        if [ "$#" -eq 1 ]; then check_format; else gofmt -w src scripts; fi
        ;;
    build) go build -trimpath -o bin/diffuse ./src/cli ;;
    evals) go run ./scripts/evals "$@" ;;
    smoke)
        go build -trimpath -o bin/diffuse ./src/cli
        env -i PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
            GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
            /bin/sh scripts/smoke.sh "$PWD/bin/diffuse"
        ;;
    container)
        command -v docker >/dev/null 2>&1 || {
            echo 'Docker is required for the container check.' >&2; exit 1
        }
        docker build --tag diffuse:v2-dev .
        docker run --rm --read-only --network none --cap-drop ALL \
            --security-opt no-new-privileges:true \
            --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m diffuse:v2-dev version
        docker run --rm --interactive --read-only --network none --cap-drop ALL \
            --security-opt no-new-privileges:true \
            --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m,uid=10001,gid=10001 \
            --env GIT_CONFIG_NOSYSTEM=1 --env GIT_CONFIG_GLOBAL=/dev/null \
            --env GIT_TERMINAL_PROMPT=0 \
            --entrypoint /bin/sh diffuse:v2-dev -s -- /usr/local/bin/diffuse container < scripts/smoke.sh
        ;;
    help|-h|--help) usage ;;
    *) usage; exit 2 ;;
esac
