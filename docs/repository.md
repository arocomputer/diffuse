# Repository policy and automation

## Branches and history

The repository is private while v2 is developed. `v1` is the default branch and
Python reference; `v2` is the Go development base. Always choose PR base `v2`
explicitly for new product work. Topic branches may exist while PRs are open;
they are deleted after merge. There is no `main` development branch.

Both version branches started as independent fresh root snapshots, without old
ancestry or release tags. V1's branch automation was subsequently retargeted to
`v1` through a reviewed PR. Its original source snapshot and historical backups
remain reference material. Do not push old mirrors, tags or bundles into this
repository, merge unrelated histories, or use history removal to disregard
license/attribution obligations.

The `v1` branch is a preserved snapshot of the Python implementation. v2 is written
fresh and does not copy or translate it.

## Protection and merge policy

Configured policy for both branches: required PR, up-to-date checks, resolved
review conversations, linear history, admin enforcement, no force pushes and
no branch deletion. Repository merges are squash-only. Required checks differ:

| Branch | Required checks |
| --- | --- |
| `v1` | `static-checks`, `test` |
| `v2` | `v2-ci` |

Approval count is currently zero; do not claim independent approval or code-owner
review is mandatory. CODEOWNERS identifies ownership, not protection by itself.
Settings live on the server and can drift; verify them before administrative
changes instead of assuming a file here enforces them. No admin bypass or force
push is part of the normal workflow. No merge queue is configured; add
`merge_group` handling before enabling one.

## V2 CI

Runs on pushes to `v2`, PRs targeting `v2`, and manual dispatch. The default
branch carries a different workflow at the same path; dispatch explicitly with
`--ref v2`. Job/action display names may reflect workflow registration rather
than the source branch, so verify the checked revision and job results.

The aggregate `v2-ci` depends on Go/docs checks, security scans, and native
amd64/arm64 container jobs. It fails closed on failure, cancellation or skipping.
CI uses pinned Ubuntu 24.04 runner labels and full-commit Action references.
Workflows hold read-only permissions by default and do not persist checkout
credentials. Tests use no provider secrets or operator repositories.

See [testing](testing.md) for exact scope: the image-startup check is distinct
from the real disposable PostgreSQL integration suite in the native jobs.
Neither synthetic examples nor fake provider replies are model-quality CI.

## Dependency maintenance

The v2 dependency configuration targets `v2`, but the hosting service reads it
from the default branch. It is dormant until deliberately installed on `v1` or
the default changes. Do not replace v1's updater as an accidental side effect
of v2 work. Toolchain/scanner versions and OS packages still need review;
dependency automation is not a complete supply-chain policy.

Changes to server settings, access, hooks, secrets, deployment keys, registry
ownership or external integrations need explicit scope and validation. They
are not restored by a Git push. Never export credentials into repository docs.

## V2 release prerequisites

There is no publishing workflow. Before the first product release:

1. Licensing is settled (Apache-2.0); keep `LICENSE`, `NOTICE` and `TRADEMARKS.md`
   in every distribution. See [releasing](releasing.md).
2. Agree version/tag, registry and support/platform policy.
3. Build/test native architectures from reviewed commits and inventory runtime
   packages; base digests alone do not freeze apt package resolution.
4. Generate SBOM/provenance, sign immutable artifact digests, and document
   verification with narrow publishing permissions.
5. Verify artifacts can be obtained through the intended distribution channel,
   with durable release records and a tested install/upgrade/recovery path.

V1's legacy release workflow is not a v2 release mechanism. Do not enable it by
publishing a v2 tag or copying its registry names. A future public repository
or paid hosting offering does not authorize plan gates or mandatory cloud calls
in the self-hosted product.
