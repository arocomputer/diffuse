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

Pilot [automatic reviews on one trusted machine](docs/github.md#review-on-your-machine)
with the shared GitHub App. Verify sign-in, publication, restart recovery and
revocation on a disposable PR before expanding access. Replace operator key
approval with verified administrator enrollment before opening registration
to other organizations. Keep [CI](docs/github.md#workflow) optional.
