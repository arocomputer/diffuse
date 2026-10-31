#!/bin/sh
# Exercise the built artifact in a disposable container, never an operator repo.
set -eu
test "$(id -u)" = 10001
test -s /etc/ssl/certs/ca-certificates.crt
git --version
diffuse version
directory=$(mktemp -d /tmp/diffuse-runtime.XXXXXX)
cd "$directory"
git init -q
printf 'before\n' > example.txt
git add example.txt
git -c user.name='Diffuse runtime check' -c user.email=runtime@example.invalid commit -qm fixture
printf 'after\n' > example.txt
diffuse capture > manifest.json
grep -q '"text": "after"' manifest.json
staged=$(git diff --cached --name-only)
test -z "$staged"
