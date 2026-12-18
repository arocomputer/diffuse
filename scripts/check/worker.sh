#!/bin/sh
# Verify the library, notices and embedded bytes together without rewriting source.
set -eu
if [ ! -x node_modules/.bin/tsc ]; then
    echo 'Run ./x setup to install the worker dependencies.' >&2
    exit 1
fi
./node_modules/.bin/tsc
bun -e '
  const pkg = await Bun.file("node_modules/@arocomputer/ai/package.json").json()
  const version = (await Bun.file("scripts/release/sbom/ai.version").text()).trim()
  if (pkg.name !== "@arocomputer/ai" || pkg.license !== "Apache-2.0" || pkg.version !== version ||
      Object.keys(pkg.dependencies ?? {}).length || Object.keys(pkg.optionalDependencies ?? {}).length)
    throw Error("Review AI dependencies, NOTICE and the SBOM before upgrading")
'
library=node_modules/@arocomputer/ai
cmp LICENSE "$library/LICENSE"
lines=$(wc -l < "$library/NOTICE" | tr -d ' ')
tail -n "$lines" NOTICE | cmp - "$library/NOTICE"

bundle=$(mktemp "${TMPDIR:-/tmp}/diffuse-worker.XXXXXX")
trap 'rm -f "$bundle"' EXIT
bun build src/harness/worker.ts --target=bun > "$bundle"
if ! cmp "$bundle" src/harness/worker.js; then
    echo "Embedded worker is stale. Run ./x worker" >&2
    exit 1
fi
