# Agents

`diffuse review` can run Claude Code or Codex with your own subscription instead of
the built-in `diffuse` reviewer. Diffuse does not reimplement the agent: it captures and pins the
change, hands the agent a read-only copy and the same brief the `diffuse` reviewer
works under, and accepts the answer only if the shared report validator confirms it
against the pinned input.

## Subscriptions and credentials

Diffuse never reads, stores, copies or uses a subscription token. `claude` and `codex`
are the vendors' own unmodified binaries, pinned and checksum-verified; each signs in
through its own flow into its own folder under `~/.diffuse/agents/<name>`, and only
that binary ever touches what it stored there. Hosted and CI use takes an API key for
the `diffuse` reviewer's provider, named in the config and read from the environment.
Diffuse does not offer a "Sign in with Claude", and it does not route requests through
a person's plan credentials: a request to a model goes either from the vendor's own
binary with its own sign-in, or from the `diffuse` reviewer with your API key in the
request header, never anywhere else.

## Diffuse keeps its own copy

```sh
diffuse setup            # choose Claude Code or Codex; installs and signs in
diffuse review
diffuse update           # check for a Diffuse release and update installed agents to this build's pins
```

The agent Diffuse runs is **its own copy**, kept under `~/.diffuse/agents/<name>` and
never mixed with one you installed yourself. `setup` downloads the version this Diffuse
is pinned to from the vendor's own release location and checks it against a SHA-256 that
ships inside Diffuse, so a release of Diffuse names exactly which bytes it will run. A
mismatch is refused, not installed. The directory is also the agent's `HOME`, so its
sign-in is separate from your own: Diffuse never reads, copies or modifies your agent's
files or login, and signing in here does not sign you in (or out) anywhere else.
Pinning means the flags Diffuse relies on are the ones it was tested against, whatever
your own copy's version. Each copy is about 300 MB. Codex also needs its separate
`codex-code-mode-host` helper beside it (about 78 MB, pinned and verified the same way);
without it Codex cannot read a file, so `doctor` and `review` report a copy missing it and
`diffuse update` repairs it. When bumping the Codex pin, change the helper's URLs and
checksums together with the agent's.

`setup` then signs in with the vendor's own flow. On a machine with no browser (an SSH
session, a server) it switches automatically: Codex uses a device code you enter from
another device, and Claude Code prints a link to open elsewhere and a prompt to paste
the code back. Diffuse never sees or stores the credential; the vendor's tool does.
`diffuse update` brings installed copies to this build's pinned versions without signing
you out and explicitly checks for a newer Diffuse release ([update](usage.md#update)).
`--check` reports only Diffuse versions and skips the agents. Build targets are Linux and macOS
on amd64 and arm64; Alpine/musl Claude Code builds are not offered. Whether a
subscription may be used this way is governed by the provider's terms, which Diffuse
does not check.

| Kind | Runs | Credential |
| --- | --- | --- |
| `claude` | Claude Code in print mode, limited to `Read`, `Grep` and `Glob` | The sign-in in its own directory |
| `codex` | `codex exec` with its read-only sandbox, ephemeral session | The sign-in in its own directory |

Check the result any time:

```sh
diffuse doctor
ok   reviewer: claude
ok   installed: Claude Code 2.1.314 (diffuse's own copy, up to date)
ok   configuration: claude at ~/.diffuse/agents/claude/bin/claude, sandbox bwrap
ok   starts in the sandbox: 2.1.314 (Claude Code)
ok   signed in: ...
```

`doctor` runs the agent's `--version` and sign-in status inside the same sandbox and
environment a review uses, sends no source and calls no model. For the `diffuse`
reviewer it checks the provider's endpoint, the model and that the key variable is set.

## What the agent can see

Each run writes a temporary directory containing `base/` and `head/` copies of the
admitted files (disclosure exclusions are absent), `change.diff` with their unified
diff, and `change.json` with the changed files, the commentable added lines, the
exclusions, the operator's instructions, the repository guidance and, when publishing,
the findings already on the pull request (`already_reported`, data to avoid repeats).
The prompt is the
shared brief (`src/agents/share/instructions.md`) with where things are and the JSON
object to answer with; the `diffuse` reviewer gets the same brief ending in its
tools. The agent runs there with a
scrubbed environment: a fixed `PATH`, forwarded proxy/certificate and locale variables,
`HOME` and `TMPDIR` pointing at private directories, the vendor config variable, and
only what `pass_env` names. `PATH` is `/usr/local/bin:/usr/bin:/bin` followed by the
resolved agent executable's directory; the operator's `PATH` is never forwarded,
even through `pass_env`. Nothing else from your shell is inherited. The temporary
directory is deleted afterwards.

Diffuse attaches the pinned change identity to the agent's report itself, so an agent
cannot forge or omit it. Output is rejected as a whole if it has unknown fields, an
outcome other than `completed` or `partial`, or fails validation: findings must quote
a changed line exactly and belong to reviewed files. An unparseable or failed run is
a `failed` report, never a clean one. The run has a time budget (default 10 minutes),
a 2 MiB output limit, and is killed with its whole process group on timeout or Ctrl-C.

## Sandbox

By default the agent runs inside [bubblewrap](https://github.com/containers/bubblewrap)
on Linux. It starts with an empty filesystem and exposes these host paths only:

- Read-only system runtimes and tools: `/usr`, `/bin`, `/sbin`, `/lib` and `/lib64`,
  preserving merged-usr symlinks. Their directory contents are exposed, including
  locally installed tools and data under `/usr/local`; symlinks inside them work only
  when their targets are also reachable through the mounts listed here.
- Read-only `/etc` entries: `alternatives`, `resolv.conf`, `hosts`, `nsswitch.conf`, `ssl`,
  `ca-certificates`, `pki/tls`, `pki/ca-trust`, `passwd`, `group`, `localtime` and
  `ld.so.cache`. Optional entries are omitted when absent. File binds follow the
  host's symlinks, so a resolver file under `/run` is available as `/etc/resolv.conf`
  without exposing its containing directory.
- Read-only `/var/lib/ca-certificates`, when present, so openSUSE's
  `/etc/ssl/ca-bundle.pem` symlink can reach its trust store.
- The agent's private home, read-only, with its own state directory in it (`.claude`
  or `.codex`, holding the sign-in) writable; the captured workspace, read-only; and
  this run's output and temp directories, writable. Because the home itself is
  read-only, the agent cannot unlink or rename `bin`, or a symlink standing in for it,
  and plant an executable that the next run or the unsandboxed sign-in would launch.
- The resolved agent executable's entire directory, read-only, also when it lies
  outside the home. This supports the `executable` setting and adjacent helpers.
  The executable, the home and the run directories are symlink-resolved before launch
  (a relocated `~/.diffuse` is bound at its real path only), so no writable alias of
  the home reaches the executable; the launcher directory and unrelated operator
  `PATH` directories are not exposed.

The sandbox also has its own `/proc` for an isolated PID namespace, a minimal `/dev`
and a fresh writable `/tmp`. IPC and UTS namespaces are isolated, capabilities are
removed, and the filesystem root and mount scaffolding are read-only. Other host paths
are absent, including other users' homes, all unlisted `/etc` entries, the rest of
`/var`, host `/tmp` and `/run`, except for explicitly bound agent/run directories above.
No host root mount or general home-directory mount is present.

If bubblewrap is not installed, `review` refuses to start rather than run without
isolation; set `sandbox = "none"` in the config to choose that explicitly. Then the
agent can read any file your user can, and a prompt injection in the reviewed code
could try to make it include such content in a finding.

### The `diffuse` reviewer's `bash` sandbox

The built-in reviewer's `bash` tool ([how it works](how-it-works.md#the-sandboxed-bash-tool))
uses the same bubblewrap mounts for the system (`/usr`, `/bin`, `/sbin`, `/lib`,
`/lib64`, the `/etc` entries above and `/var/lib/ca-certificates`, all read-only) and
exposes nothing else of the host: no agent home, no executable directory, no output
directory. Each command gets a private copy of the admitted source (`base/`, `head/`,
`change.diff`, `change.json`) read-only at its own path, a fresh empty `/tmp` that is
also `HOME` and `TMPDIR`, `PATH=/usr/local/bin:/usr/bin:/bin`, `LC_ALL=C`, and no other
environment: not the operator's variables, not the provider key. Unlike an agent it has
**no network**: every namespace is unshared, so the sandbox's network has only an empty
loopback. Capabilities are dropped and the root is read-only. A test runs real commands
in it and checks a sentinel beside the checkout cannot be read, the copy cannot be
written, a listener on the host is not visible, and a command over its limit is
killed. Where bubblewrap or unprivileged namespaces are missing, the tool is not
offered and the reviewer keeps `read` and `search`; it never runs a command outside the
sandbox.

Known limits, stated plainly:

- **Network is shared** for the agents. Diffuse does not restrict their outbound
  connections or access to host network services. Vendor tool restrictions are not an
  egress boundary: Claude is limited to read and search tools; Codex's inner sandbox is
  unverified inside bubblewrap. The network design below is not implemented. (The
  `diffuse` reviewer's `bash` sandbox above has no network at all.)
- **Allowed directory contents are exposed.** This includes `/etc/alternatives`, the
  listed certificate directories and `/var/lib/ca-certificates`; other `/etc` entries
  stay hidden unless explicitly bound as agent/run directories. Symlinks within a
  bound directory do not expose targets outside the mounts. Keep custom executables
  and the agent's home in dedicated directories: their contents, including the agent's
  own sign-in, are accessible to the agent. Dependencies outside the listed mounts
  are not automatically mounted. Forwarded certificate variables do not
  expose files outside the allowlist; custom trust stores there will be unavailable.
- **macOS and Windows** have no bubblewrap. There is no isolation there yet. The fixed
  agent `PATH` also applies with `sandbox = "none"` and during sign-in.
- The vendor flags were checked against Claude Code 2.1 and Codex 0.166 (both accepted
  them and reached their sign-in or model stage). A CLI update can change them. No
  live model run, and so no real review, is part of the tests. The filesystem allowlist
  is tested with shell stand-ins, not the pinned vendor binaries.

### Not built yet: provider-only network access

An offline, disposable prototype tested this layout with a stand-in agent and a local
HTTPS server: bubblewrap with `--unshare-net`; a UNIX socket bound into the sandbox;
a loopback TCP listener inside it that relayed bytes to that socket; and an HTTPS
CONNECT proxy outside the namespace. The fake agent used `HTTPS_PROXY`/`HTTP_PROXY`
with Go's proxy-aware HTTP transport. An exact allowed authority reached the TLS
server, a different authority received HTTP 403 and was recorded as a refusal, and a
direct connection to the host server failed. The prototype was removed; no proxy,
bridge, network allowlist or network-control setting ships in Diffuse.

That result establishes transport feasibility only. The pins in `src/agents/claude/claude.go`
and `src/agents/codex/codex.go` contain
artifact URLs and hashes, not a verified inventory of runtime provider endpoints.
Download hosts are not evidence of model, subscription, refresh or telemetry hosts.
Neither pinned agent was run for this experiment, so their proxy handling and complete
endpoint requirements remain unverified. A sound implementation would need:

1. **Namespace and bridge.** Start the agent and a small trusted bridge in the same
   isolated network namespace, with loopback only and no host network interface.
   Bind only a per-run UNIX socket into a dedicated directory. The bridge listens on
   sandbox loopback and relays to the host proxy. Supervise both processes with the
   review timeout; a failed proxy or bridge must fail the run without a network fallback.
2. **Proxy and environment.** Set both cases of `HTTPS_PROXY` and `HTTP_PROXY` to the
   bridge, clear both cases of `NO_PROXY`, and prevent `pass_env` from overriding these.
   Accept only CONNECT to an exact approved hostname on port 443; reject plain HTTP,
   IP literals, wildcards and arbitrary ports. Resolve on the host, reject loopback,
   private, link-local and other non-public addresses after resolution, and dial the
   validated address to avoid a second DNS lookup. Bound connections, headers and
   timeouts; propagate cancellation. Record refused authorities safely without URL
   paths, payloads or credentials. A raw CONNECT authority check alone cannot bind TLS
   to that hostname on shared hosting: require matching TLS SNI and reject opaque or
   unsupported handshakes before tunnelling; this also needs adversarial tests.
3. **Allowlist source.** Store reviewed exact hostnames alongside each version in the
   agent's spec (`src/agents/claude/claude.go`, `src/agents/codex/codex.go`), backed by vendor
   documentation and observed traffic for that exact artifact. Pass them through
   `agents/select.go` to preserve package layering. Refresh them
   with every pin bump. Missing evidence must keep the feature unshipped or explicitly
   off; there is currently no setting to enable it.
4. **Failure modes.** Token refresh, redirects to new hosts, WebSockets/streaming,
   telemetry, proxy bypasses and ignored proxy variables must either work through the
   approved tunnel or fail visibly. Custom proxy/certificate deployments need a defined
   policy. DNS changes, bridge failure and unavailable network namespaces must never
   restore unrestricted egress. An allowlist still permits disclosure to the approved
   provider and is not a secret detector.
5. **Live checks per pin.** For Claude Code 2.1.314 and Codex 0.166.0 (including its
   code-mode helper), test `--version`, sign-in status, an already-authorized session's
   refresh and a small streamed review with an admitted file read. Trace all attempted
   CONNECT authorities; confirm both agents and helpers honor the proxy variables,
   exercise refusal of an unapproved host and direct egress, and repeat across supported
   Linux architectures. Keep interactive sign-in's browser/device flow separate and
   state its network boundary. These checks require explicit network/account permission
   and were not performed here.
