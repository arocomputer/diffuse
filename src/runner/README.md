# Runner (planned)

External agent execution, credential handling, cancellation, bounded workspace
delivery, and isolation belong here. The runner must not receive the database
credentials, GitHub App key, or authority to publish a review.

Do not assume agent permissions, Docker, or an egress allowlist alone provide a
sandbox. Prove the intended isolation on the actual execution platform before
accepting untrusted workloads. No runner or sandbox is implemented yet.
