#!/bin/sh
# Test the actual CLI against private, disposable input; no operator repo or model.
# Pass the absolute binary path.
set -eu
umask 077
[ "$#" -eq 1 ] || exit 2
binary=$1
case "$binary" in /*) ;; *) echo 'Expected an absolute binary path.' >&2; exit 2 ;; esac
test -x "$binary"
directory=$(mktemp -d "${TMPDIR:-/tmp}/diffuse-smoke.XXXXXX")
trap 'rm -rf "$directory"' 0
trap 'exit 130' INT
trap 'exit 143' HUP TERM
# An empty home: nothing is set up, and the operator's own ~/.diffuse is never read.
mkdir "$directory/home"
HOME=$directory/home
export HOME
"$binary" version
"$binary" help > /dev/null
"$binary" review --help > /dev/null 2>&1
# With no reviewer set up and no terminal to run setup on, review exits 2 and says so.
code=0
"$binary" review < /dev/null > /dev/null 2> "$directory/unconfigured.txt" || code=$?
test "$code" -eq 2
grep -q 'diffuse setup' "$directory/unconfigured.txt"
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
