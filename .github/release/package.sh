#!/bin/sh
# Build one release archive, without publishing. Run from the repository root with
# VERSION, GOOS and GOARCH set; an optional output directory replaces dist.
set -eu
: "${VERSION:?set VERSION to the release version}"
: "${GOOS:?set GOOS to the target OS}"
: "${GOARCH:?set GOARCH to the target architecture}"
out=${1:-dist}
export CGO_ENABLED=0
name="diffuse_${VERSION}_${GOOS}_${GOARCH}"
mkdir -p "$out/$name"
go build -trimpath -ldflags "-s -w -X github.com/arocomputer/diffuse/src/cli/manage.version=${VERSION}" -o "$out/$name/diffuse" .
cp LICENSE NOTICE TRADEMARKS.md "$out/$name/"
# BSD tar must not add macOS metadata files to the release layout.
COPYFILE_DISABLE=1 tar -C "$out" -czf "$out/$name.tar.gz" "$name"
