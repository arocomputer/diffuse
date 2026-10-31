# Contributing to v2

V2 is a fresh Go foundation. `v1` remains the Python reference; target `v2` with
new work. Licensing is pending, so defer external code contributions and code
ports until the maintainer has selected a license and confirmed reuse rights.
Design discussion and bug reports are welcome in the meantime.

Once contributing is enabled:

1. Use a `<type>/<slug>` branch and a focused PR targeting `v2`.
2. Use Go 1.27.3 with a C compiler and run `./x check` and `./x build`.
3. Run `./x container` when changing packaging, process execution, native
   dependencies, or runtime filesystem behavior.
4. Include the relevant v1 reference cases when porting logic, and explain
   intentional departures. Do not recreate removed features just for parity.
5. Keep tests focused and offline. Do not call model providers in the unit
   suite. New integration tests must use disposable infrastructure, not `.env`.

`./x fmt` writes formatting; `./x fmt --check` does not. CI additionally checks
secrets, Go vulnerability advisories, workflows, shell, and native amd64/arm64
container builds. CI does not publish releases.

Report security issues privately as described in [SECURITY.md](SECURITY.md).
