# Runner

External agent execution, credential handling, cancellation, bounded workspace
delivery, and isolation belong here. The runner must not receive the database
credentials, GitHub App key, or authority to publish a review.

Do not assume agent permissions, Docker, or an egress allowlist alone provide a
sandbox. Prove the intended isolation on the actual execution platform before
accepting external untrusted processes. No process sandbox is implemented yet.

`chat.go` implements an explicitly configured Chat Completions investigation.
Only bounded read/search functions over frozen admitted bytes are exposed; no
shell, live filesystem, network tool, plugin or repository build is available.
The HTTP transport has no automatic redirects, proxies, retries or fallbacks.
Credentials are authorization headers, not prompt content. Responses, arguments,
work and elapsed time are bounded. Failures discard unvalidated findings.

Tests use fake HTTP transports, never provider accounts or network sockets.
This is not a measured default model, verified vendor subscription adapter or
proof of prompt-injection prevention. See [review](../../docs/review.md).
