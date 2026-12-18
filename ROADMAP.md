# Roadmap

Focus on reliable [local reviews](docs/usage.md) and [pull request delivery](docs/github.md)
before adding more features.

## Next

1. **Reduce missed bugs and false alarms.** On PR #73, the reviewer
   caught a reversal of the Markdown fix in isolation but missed the
   interaction between `--all` and Markdown on the larger patch. A replay
   exposed premature eviction of the last diff page. A regression test now
   covers that case. Replaying the same inspections with the page retained
   hit the completion limit on both versions. Prioritize reliable
   decisions within the existing budget. Compare original and corrected
   versions of unrelated changes where new data reaches an existing consumer.
   Track misses, false alarms, partial reviews, repeated reads, latency and
   token use together. Keep regression tests beside the affected code.
2. **Verify delivery on GitHub.** The local tests cover deduplication,
   reassessment and stale heads. Use a disposable pull request in a trusted
   repository to check workflow permissions, inline placement and check runs
   on open and when leaving draft. Rerun, fix the issue, then push during
   a review to check that stale results stop publishing.
3. **Prepare the first release.** Agree on artifact identity and support policy.
   Follow the [release checklist](docs/development.md#releasing) for the dry run,
   owner approval, attestations and installation checks.

## Team setup after validation

Start with [one CI workflow](docs/github.md#connecting-a-team) and repository
secrets. If teams need a shared bot identity, pilot the
[optional GitHub App](docs/github.md#optional-diffuse-github-app-proposal)
on one trusted installation. Keep the CLI independent of that service.
