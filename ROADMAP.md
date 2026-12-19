# Roadmap

Focus on reliable [local reviews](docs/usage.md) and [pull request delivery](docs/github.md)
before adding more features.

## Next

1. **Measure review quality within the existing budget.** On two reconstructed
   changes, Sol and Astra caught the Markdown and executable-bit defects.
   Terra missed both. All three missed a failed history lookup that could
   leave a PR looking clean. With the error-path hints in
   [#82](https://github.com/arocomputer/diffuse/pull/82), Astra caught that
   failure on the focused and larger changes and did not flag it on the
   corrected path. The larger replay used more requests. Check unrelated
   error paths for false alarms and measure token use before changing defaults.
   Keep [model selection](docs/configuration.md#review-models) opt-in. Compare
   reviewers from different labs on changes with known authorship.
2. **Prepare the first release.** Agree on artifact identity and support policy.
   Follow the [release checklist](docs/development.md#releasing) for the dry run,
   owner approval, attestations and installation checks.

## Team setup

Disposable PRs [#78](https://github.com/arocomputer/diffuse/pull/78) and
[#79](https://github.com/arocomputer/diffuse/pull/79) verified GitHub Actions
permissions, draft and ready events, inline placement, deduplication on rerun,
reassessment after a fix and stale head handling. A scripted provider kept
the model responses deterministic. The runs used the workflow token.

[Automatic reviews](docs/github.md#review-on-your-machine) use the same review engine
on a trusted machine. [PR #87](https://github.com/arocomputer/diffuse/pull/87)
verified draft handling, inline reporting, duplicate suppression and reassessment
through the shared App. The operator approved that machine directly.

Before expanding beyond one installation, verify administrator enrollment and
revocation on a second trusted machine. Keep [CI](docs/github.md#workflow) optional.
