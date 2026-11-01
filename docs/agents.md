# Agents

`diffuse review` can run Claude Code or Codex with your own subscription instead of
calling a model API. Diffuse does not reimplement the agent: it captures and pins the
change, hands the agent a read-only copy, and accepts the answer only if the shared
report validator confirms it against the pinned input.

## Diffuse keeps its own copy

```sh
diffuse setup            # choose Claude Code or Codex; installs and signs in
diffuse review
diffuse update           # later: move to the versions this Diffuse is pinned to
```

The agent Diffuse runs is **its own copy**, kept under `~/.diffuse/agents/<name>` and
never mixed with one you installed yourself. `setup` downloads the version this Diffuse
is pinned to from the vendor's own release location and checks it against a SHA-256 that
ships inside Diffuse, so a release of Diffuse names exactly which bytes it will run. A
mismatch is refused, not installed. The directory is also the agent's `HOME`, so its
sign-in is separate from your own: Diffuse never reads, copies or modifies your agent's
files or login, and signing in here does not sign you in (or out) anywhere else.
Pinning means the flags Diffuse relies on are the ones it was tested against, whatever
your own copy's version. Each copy is about 300 MB.

`setup` then signs in with the vendor's own flow. On a machine with no browser (an SSH
session, a server) it switches automatically: Codex uses a device code you enter from
another device, and Claude Code prints a link to open elsewhere and a prompt to paste
the code back. Diffuse never sees or stores the credential; the vendor's tool does.
`diffuse update` brings installed copies to the pinned versions without signing you out
(Diffuse itself will update here once releases exist). Build targets are Linux and macOS
on amd64 and arm64; Alpine/musl Claude Code builds are not offered. Whether a
subscription may be used this way is governed by the provider's terms, which Diffuse
does not check.

| Kind | Runs | Credential |
| --- | --- | --- |
| `claude` | Claude Code in print mode, limited to `Read`, `Grep` and `Glob` | The sign-in in its own directory |
| `codex` | `codex exec` with its read-only sandbox, ephemeral session | The sign-in in its own directory |
| `command` | Any program: prompt on stdin, one JSON report on stdout | Whatever you forward with `pass_env` |

Check the result any time:

```sh
diffuse doctor
ok   profile: "default", kind claude
ok   installed: Claude Code 2.1.314 (Diffuse's own copy, up to date)
ok   configuration: claude at ~/.diffuse/agents/claude/bin/claude, sandbox bwrap
ok   starts in the sandbox: 2.1.314 (Claude Code)
ok   signed in: ...
```

`doctor` runs the agent's `--version` and sign-in status inside the same sandbox and
environment a review uses, sends no source and calls no model. For API profiles it
checks the endpoint, the model and that the key variable is set.

## What the agent can see

Each run writes a temporary directory containing `base/` and `head/` copies of the
admitted files (disclosure exclusions are absent), and `change.json` with the changed
files, the commentable added lines and the exclusions. The agent runs there with a
scrubbed environment: `PATH`, proxy and certificate variables, `HOME` and `TMPDIR`
pointing at private directories, the vendor config variable, and only what `pass_env`
names. Nothing else from your shell is inherited. The directory is deleted afterwards.

Diffuse attaches the pinned change identity to the agent's report itself, so an agent
cannot forge or omit it. Output is rejected as a whole if it has unknown fields, an
outcome other than `completed` or `partial`, or fails validation: findings must quote
a changed line exactly and belong to reviewed files. An unparseable or failed run is
a `failed` report, never a clean one. The run has a time budget (default 10 minutes),
a 2 MiB output limit, and is killed with its whole process group on timeout or Ctrl-C.

## Sandbox

By default the agent runs inside [bubblewrap](https://github.com/containers/bubblewrap)
(Linux): the filesystem is read-only, your home directory, `/root`, `/run` and `/tmp`
are replaced by empty directories, only the agent's state directory and this run's
scratch directories are writable, and the change copy is read-only. If bubblewrap is
not installed, `review` refuses to start rather than run without isolation; set
`sandbox = "none"` in the profile to choose that explicitly. Then the agent can read
any file your user can, and a prompt injection in the reviewed code could try to make
it include such content in a finding.

Known limits, stated plainly:

- **Network is shared.** The agent must reach its provider, so Diffuse does not
  restrict outbound connections. Claude is limited to read and search tools, so it
  has no shell to send data with. Codex has a shell; its own read-only sandbox blocks
  network for shell commands, but that inner sandbox is unverified inside bubblewrap.
- **Executables under your home** are re-exposed read-only (the agent binary and `PATH`
  entries inside the hidden home). An unusual install layout may need `sandbox = "none"`.
- **macOS and Windows** have no bubblewrap. There is no isolation there yet.
- The vendor flags were checked against Claude Code 2.1 and Codex 0.166 (both accepted
  them and reached their sign-in or model stage). A CLI update can change them. No
  live model run, and so no real review, is part of the tests.

## The command kind

A `command` profile is the escape hatch for any tool. Diffuse writes the prompt to its
stdin and reads one JSON object from stdout:

```json
{"outcome": "completed", "reviewed_files": ["a.go"], "reason": "",
 "findings": [{"path": "a.go", "line": 12, "title": "...", "body": "...", "evidence": "<exact line>"}]}
```

Prose or a Markdown fence around the object is tolerated. Everything else about the
run, including the sandbox, is identical.
