## Change

What changes, and why?

## Validation

- [ ] `./x check`
- [ ] `./x build` for application/build changes
- [ ] `./x smoke` for CLI/capture changes
- [ ] `./x audit` (or explain unavailable tools/network)
- [ ] `./x container` for runtime, dependency, or Docker changes
- [ ] Relevant docs updated; unimplemented behavior is not described as shipped

For a v1 port, name the reference files and the behavior intentionally changed.
Explain any checks not run. Link the issue with `closes #...` when applicable.

## Boundaries and limitations

Does this change read source, run processes, change credentials/network access,
add dependencies, or alter captured identity/coverage? Describe the safety and
regression checks. Never attach private capture manifests or operator secrets.
