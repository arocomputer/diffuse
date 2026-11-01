# Bring your own agent

`diffuse review` can run an agent CLI you already use, with your own subscription or
key, instead of calling a Chat Completions endpoint. Diffuse does not reimplement the
agent. It captures and pins the change, hands the agent a read-only copy, and accepts
the answer only if the shared report validator confirms it against the pinned input.

| Kind | Runs | Credential |
| --- | --- | --- |
| `claude` | Claude Code in print mode, limited to `Read`, `Grep` and `Glob` | Its own login (`diffuse login`) or a forwarded `ANTHROPIC_API_KEY` |
| `codex` | `codex exec` with its read-only sandbox, ephemeral session | Its own login (`diffuse login`) or a forwarded key |
| `command` | Any program: prompt on stdin, one JSON report on stdout | Whatever you forward with `pass_env` |

```sh
diffuse init --kind claude        # writes profile "claude"
diffuse login claude              # the vendor's own sign-in, into ~/.diffuse/agents/claude
diffuse review
```

On a machine with no browser pass the vendor's flag through, for example
`diffuse login codex -- --device-auth`. Diffuse never reads or stores the credential.
The agent's HOME is `~/.diffuse/agents/<profile>`, so its login stays separate from
your real one. Whether a subscription may be used this way is governed by the
provider's terms, which Diffuse does not check.

Check a profile before relying on it:

```sh
diffuse doctor claude
ok   configuration: claude at /usr/local/bin/claude, sandbox bwrap
ok   starts in the sandbox: 2.1.314 (Claude Code)
FAIL signed in: not signed in; run 'diffuse login' for this profile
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
