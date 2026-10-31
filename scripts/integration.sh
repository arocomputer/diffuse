#!/bin/sh
# Start only an owned, socket-only disposable PostgreSQL cluster; never an operator DSN.
set -eu
umask 077
bindir=${DIFFUSE_TEST_PG_BINDIR:-}
if [ -z "$bindir" ]; then
    if [ -x /usr/lib/postgresql/17/bin/initdb ]; then
        bindir=/usr/lib/postgresql/17/bin
    elif command -v pg_config >/dev/null 2>&1; then
        bindir=$(pg_config --bindir)
    else
        echo 'PostgreSQL 17 binaries are required; set DIFFUSE_TEST_PG_BINDIR.' >&2
        exit 1
    fi
fi
for binary in initdb pg_ctl createdb; do
    test -x "$bindir/$binary" || { echo "Missing PostgreSQL tool: $binary" >&2; exit 1; }
done
case $("$bindir/initdb" --version) in
    *'PostgreSQL) 17.'*) ;;
    *) echo 'The integration cluster requires PostgreSQL 17.' >&2; exit 1 ;;
esac
directory=$(mktemp -d "${TMPDIR:-/tmp}/diffuse-db.XXXXXX")
started=0
cleanup() {
    if [ "$started" -eq 1 ]; then
        "$bindir/pg_ctl" -D "$directory/data" -m immediate -w stop >/dev/null 2>&1 || return 1
    fi
    rm -rf "$directory"
}
trap cleanup 0
trap 'exit 130' INT
trap 'exit 143' HUP TERM
mkdir "$directory/socket"
# Ignore operator PG environment and credentials. LD_LIBRARY_PATH supports privately extracted tools.
if [ -n "${DIFFUSE_TEST_PG_SHAREDIR:-}" ]; then
    env -i PATH="$PATH" LC_ALL=C LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" \
        "$bindir/initdb" -D "$directory/data" -L "$DIFFUSE_TEST_PG_SHAREDIR" --no-locale --encoding=UTF8 --username=diffuse_test --auth=trust > "$directory/init.log"
else
    env -i PATH="$PATH" LC_ALL=C LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" \
        "$bindir/initdb" -D "$directory/data" --no-locale --encoding=UTF8 --username=diffuse_test --auth=trust > "$directory/init.log"
fi
started=1
if ! env -i PATH="$PATH" LC_ALL=C LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" \
    "$bindir/pg_ctl" -D "$directory/data" -l "$directory/server.log" \
    -o "-h '' -k '$directory/socket' -p 5432 -c unix_socket_permissions=0700 -c fsync=off" -w start >/dev/null; then
    cat "$directory/server.log" >&2
    exit 1
fi
env -i PATH="$PATH" LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" \
    "$bindir/createdb" -h "$directory/socket" -p 5432 -U diffuse_test diffuse_test
cli=${DIFFUSE_TEST_CLI:-}
if [ -z "$cli" ]; then
    cli="$directory/diffuse"
    go build -trimpath -o "$cli" ./src/cli
fi
test -x "$cli" || { echo 'Missing integration CLI binary.' >&2; exit 1; }
if [ -n "${DIFFUSE_TEST_BINARY:-}" ]; then
    test -x "$DIFFUSE_TEST_BINARY" || { echo 'Missing compiled integration test binary.' >&2; exit 1; }
    set -- "$DIFFUSE_TEST_BINARY" -test.timeout=2m
else
    set -- go test -race -count=1 -timeout=2m -tags=integration ./src/store
fi
env -i PATH="$PATH" HOME="$directory" GOENV=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly \
    GOPATH="$(go env GOPATH)" GOCACHE="$(go env GOCACHE)" GOPROXY=off GOSUMDB=off \
    TMPDIR="$directory" LD_LIBRARY_PATH="${LD_LIBRARY_PATH:-}" \
    DIFFUSE_TEST_CLI="$cli" \
    DIFFUSE_TEST_DATABASE_URL="postgres://diffuse_test@/diffuse_test?host=$directory/socket&sslmode=disable" \
    "$@"
