#!/bin/sh
# Test the actual CLI against private, disposable input; no operator repo or model.
# Pass the absolute binary path, optionally followed by 'container' for UID/CA checks.
set -eu
umask 077
[ "$#" -eq 1 ] || { [ "$#" -eq 2 ] && [ "$2" = container ]; } || exit 2
binary=$1
case "$binary" in /*) ;; *) echo 'Expected an absolute binary path.' >&2; exit 2 ;; esac
test -x "$binary"
if [ "$#" -eq 2 ]; then
    test "$(id -u)" = 10001
    test -s /etc/ssl/certs/ca-certificates.crt
fi
"$binary" version
"$binary" help > /dev/null
"$binary" review --help > /dev/null 2>&1
code=0
"$binary" review > /dev/null 2>&1 || code=$?
test "$code" -eq 2
directory=$(mktemp -d "${TMPDIR:-/tmp}/diffuse-smoke.XXXXXX")
trap 'rm -rf "$directory"' 0
trap 'exit 130' INT
trap 'exit 143' HUP TERM
mkdir "$directory/repository"
cd "$directory/repository"
git init -q
printf 'before\n' > example.txt
git add example.txt
git -c user.name='Diffuse smoke test' -c user.email=smoke@example.invalid commit -qm fixture
base=$(git rev-parse HEAD)
printf 'committed\n' > example.txt
git add example.txt
git -c user.name='Diffuse smoke test' -c user.email=smoke@example.invalid commit -qm feature
printf 'staged\n' > example.txt
git add example.txt
printf 'after\n' > example.txt
printf 'untracked\n' > extra.txt
index=$(git hash-object --no-filters .git/index)
"$binary" review --dry-run --format json --base "$base" > "$directory/committed.json"
grep -q '"text": "committed"' "$directory/committed.json"
if grep -q '"text": "after"' "$directory/committed.json"; then
    echo 'Committed dry run included dirty source.' >&2
    exit 1
fi
"$binary" review --dry-run --format json --working > "$directory/default.json"
grep -q '"text": "after"' "$directory/default.json"
if grep -q '"path": "extra.txt"' "$directory/default.json"; then
    echo 'Working dry run included an untracked file.' >&2
    exit 1
fi
"$binary" review --dry-run --format json --working --include-untracked > "$directory/explicit.json"
grep -q '"path": "extra.txt"' "$directory/explicit.json"
test "$index" = "$(git hash-object --no-filters .git/index)"
code=0
"$binary" review --dry-run --format json --base diffuse-missing-base > "$directory/error.json" 2> "$directory/error.txt" || code=$?
test "$code" -eq 3
test ! -s "$directory/error.json"
printf 'CLI smoke test passed.\n'
