# Branches, protection and publication

## Fresh local repository

- `v1` is the intended default branch: the original Python files, with one new
  root commit and no old ancestry. Its file tree, including LICENSE, is preserved.
- `v2` contains this Go foundation in a separate new root commit.
- There is no `main` branch, old tag, remote configuration or imported old commit
  history in the prepared local repository.

The old repository and uncommitted foundation were backed up separately. Do not
push those backups or use `--mirror`, `--all`, or `--allow-unrelated-histories`
to move them into the new repository. Compare files through `git show v1:<path>`;
port useful behavior in focused v2 PRs rather than merging the branch histories.

## GitHub setup still required

The maintainer is handling deletion and recreation of the remote repository.
The local preparation did not delete, create, push, or change settings on GitHub.
Create the replacement as **private and empty**, without a README, license,
initial commit, or initial branch. Verify it is a new repository, not the old
repository with its visibility changed. Removing ancestry does not remove
license obligations or other people's public copies.

Only from the fresh local repository, after verifying that the remote is the
new, private, empty repository:

```sh
git remote add origin https://github.com/arocomputer/diffuse.git
git push --atomic origin v1 v2
gh repo edit arocomputer/diffuse --default-branch v1
```

Do not run these commands from the old clone or either history backup. Confirm
that the remote has exactly two branches, no old tags, and `v1` as default.

Restore protections from the saved branch/ruleset metadata, adapting check names
to each branch. Require the v2 workflow's aggregate **`v2-ci`** gate on `v2`,
up-to-date branches, resolved review conversations, and no force pushes/deletion.
The old settings also required PRs and squash-only, linear-history changes via a
ruleset; do not mistake classic branch protection alone for the complete policy.
Do not require a merge queue until workflows handle `merge_group`.

The v1 snapshot is intentionally byte-for-byte unchanged. Its workflows still
target `main` in several places; retarget them explicitly before expecting v1
checks or automation to run. Do not configure required v1 check names until the
corresponding workflows actually report them. `CODEOWNERS` and workflow files
do not enforce protection by themselves.

Repository secrets, Actions settings, webhooks, deploy keys and integrations
are not restored by a Git push. GitHub cannot export secret values or private
keys; recreate them from the operator's secret manager. Review obsolete v1
automation before enabling it on the new default branch.

## CI and dependency updates

V2 CI runs on PRs targeting `v2`, pushes to `v2`, and manual dispatch once the
workflow is available to GitHub. All required jobs feed `v2-ci`, which fails if
any job fails, is cancelled, or is skipped. It tests the Go scaffold, not the
future reviewer, schema or provider integrations.

The dependency-update configuration targets `v2`, but GitHub reads Dependabot
configuration from the repository's default branch. It is dormant here until
explicitly installed on `v1` or `v2` becomes default. Do not change `v1`'s
updater just to make the scaffold appear complete. Go toolchain pins,
scanner versions and OS package updates still need review; Dependabot is not a
complete supply-chain policy.

There is no publishing workflow. Before the first release: choose the license
and audit v1 reuse rights, settle version/tag and registry naming, enforce
reviewed-commit provenance, build/test native architectures, generate SBOMs and
provenance, sign image digests, verify anonymous artifact access, and test a
durable install/upgrade/backup/recovery path. Do not copy v1's old registry
namespace or publish an unlicensed development scaffold as a usable reviewer.
