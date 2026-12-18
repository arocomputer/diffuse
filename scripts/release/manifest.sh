#!/bin/sh
# Write the release inventory only after all four versioned archives are present.
set -eu
: "${VERSION:?set VERSION to the release version}"
out=${DIFFUSE_PACKAGE_DIR:-dist}
set --
for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
    archive="diffuse_${VERSION}_${platform}.tar.gz"
    if [ ! -s "$out/$archive" ]; then
        echo "Missing or empty archive: $out/$archive" >&2
        exit 1
    fi
    set -- "$@" "$archive"
done
go run ./scripts/release/sbom "$VERSION" > "$out/diffuse.cdx.json"
cd "$out"
shasum -a 256 "$@" diffuse.cdx.json > SHA256SUMS
