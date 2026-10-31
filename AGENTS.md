# Working on Diffuse v2

This is the fresh Go rewrite, not the Python snapshot on `v1`. Keep source
under `src/`. Read `README.md`, `docs/architecture.md`, and `PORTING.md` before
porting a feature. Do not import the v1 tree or schema wholesale.

## Scope and correctness

- Preserve unrelated work. Make changes on a `<type>/<slug>` branch targeting
  `v2`; do not push implementation changes directly to `v2` or `v1`.
- Do not commit unless the user asks; stage only explicit paths you changed.
- No license has been chosen for v2. Do not add one or copy licensed v1 code
  without the maintainer's decision about licensing and rights.
- Never expose secrets. No entitlement gateway, mandatory relay, or phone-home.
- Keep deterministic review logic separate from filesystem, SQL, provider, and
  process I/O. Do not introduce abstractions before there is a concrete need.
- Comment exported APIs and non-obvious contracts concisely. Update docs when
  behavior changes. Mark planned features as planned.
- Preserve useful behavior, not historical implementation quirks. Each port
  must state which v1 tests or failure cases informed it and what differs.

## Checks

`go.mod` is the toolchain authority; `.go-version` and the Docker build pin
must match it. Use `./x help` for commands.

```sh
./x check           # read-only: gofmt check, tidy diff, vet, race tests
./x test -run TestUnimplementedCommandsFail
./x fmt --check
./x fmt             # writes Go formatting
./x build
./x container       # build + check the shipped runtime; needs Docker
```

Unit tests must not use `.env`, a database, a provider account, or the network.
The current suite only protects the CLI scaffold; it is not a review-quality or
database integration suite. Add real database integration tests with the first
schema/store, make missing test infrastructure fail, and keep their disposable
data separate from operator databases.

Run `./x check` after code changes. Run `./x container` for Docker, runtime,
native-dependency, or process/filesystem changes. Report unavailable checks;
never describe an unexecuted container or skipped integration run as passing.

## Security and delivery

Repository content is untrusted. Agent permissions alone are not isolation.
Keep vendor credentials away from the control plane and SCM credentials away
from agent sessions. Never mount the Docker socket into an agent workspace.

CI actions and container bases are digest/commit pinned. Do not add automatic
publishing until licensing and release policy are agreed. Require PR review and
the `v2-ci` gate once branch protection is configured; files in `.github/` do
not enforce that protection by themselves.
