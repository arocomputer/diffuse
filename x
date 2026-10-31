#!/bin/sh
# Keep local development and CI on the same read-only checks and build commands.
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly

usage() {
    echo 'usage: ./x [check|lint|test|fmt [--check]|build|container|help]' >&2
    echo 'test forwards arguments to go test; other commands reject extra arguments.' >&2
}

check_format() {
    files=$(gofmt -l src)
    if [ -n "$files" ]; then
        printf 'Run ./x fmt to format:\n%s\n' "$files" >&2
        return 1
    fi
}

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    test) ;;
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
        go mod tidy -diff
        go vet ./...
        go test -race -count=1 ./...
        ;;
    lint)
        check_format
        go mod tidy -diff
        go vet ./...
        ;;
    test) go test -race -count=1 ./... "$@" ;;
    fmt)
        if [ "$#" -eq 1 ]; then check_format; else gofmt -w src; fi
        ;;
    build) go build -trimpath -o bin/diffuse ./src/cmd/diffuse ;;
    container)
        command -v docker >/dev/null 2>&1 || {
            echo 'Docker is required for the container check.' >&2; exit 1
        }
        docker build --tag diffuse:v2-dev .
        docker run --rm --read-only --network none --cap-drop ALL \
            --security-opt no-new-privileges:true \
            --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m diffuse:v2-dev version
        docker run --rm --read-only --network none --cap-drop ALL \
            --security-opt no-new-privileges:true --entrypoint /bin/sh diffuse:v2-dev \
            -ec 'test "$(id -u)" = 10001; git --version; test -s /etc/ssl/certs/ca-certificates.crt'
        ;;
    help|-h|--help) usage ;;
    *) usage; exit 2 ;;
esac
