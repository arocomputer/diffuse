#!/bin/sh
set -eu

for file do
  changes=$(git cat-file blob ":./$file" | gofmt -l)
  if [ -n "$changes" ]; then
    printf "pre-commit: run gofmt and restage %s\n" "$file" >&2
    exit 1
  fi
done
