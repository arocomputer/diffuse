-- Durable pinned jobs; provider credentials and full source trees never belong here.
CREATE TABLE diffuse.scopes (
    name text PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 256),
    generation bigint NOT NULL DEFAULT 0 CHECK (generation >= 0)
);

CREATE TABLE diffuse.jobs (
    id text PRIMARY KEY CHECK (id ~ '^[a-f0-9]{32}$'),
    scope text NOT NULL REFERENCES diffuse.scopes(name),
    generation bigint NOT NULL CHECK (generation > 0),
    dedupe_key text NOT NULL CHECK (length(dedupe_key) BETWEEN 1 AND 128),
    input_digest text NOT NULL CHECK (input_digest ~ '^[a-f0-9]{64}$'),
    request jsonb NOT NULL CHECK (jsonb_typeof(request) = 'object'),
    profile jsonb NOT NULL CHECK (jsonb_typeof(profile) = 'object'),
    exclusions jsonb NOT NULL CHECK (jsonb_typeof(exclusions) = 'array'),
    state text NOT NULL DEFAULT 'queued'
        CHECK (state IN ('queued', 'running', 'completed', 'partial', 'failed', 'cancelled', 'superseded')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    attempt_limit integer NOT NULL CHECK (attempt_limit BETWEEN 1 AND 10),
    lease_token text,
    lease_until timestamptz,
    finished_token text CHECK (finished_token IS NULL OR finished_token ~ '^[a-f0-9]{32}$'),
    result jsonb,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (scope, generation),
    UNIQUE (scope, dedupe_key),
    CHECK ((state = 'running') = (lease_token IS NOT NULL AND lease_until IS NOT NULL)),
    CHECK (lease_token IS NULL OR lease_token ~ '^[a-f0-9]{32}$'),
    CHECK ((state IN ('completed', 'partial', 'failed', 'cancelled')) = (result IS NOT NULL)),
    CHECK (finished_token IS NULL OR result IS NOT NULL),
    CHECK (octet_length(request::text) <= 4194304),
    CHECK (octet_length(profile::text) <= 16384),
    CHECK (octet_length(exclusions::text) <= 1048576),
    CHECK (result IS NULL OR octet_length(result::text) <= 2097152)
);

CREATE INDEX jobs_ready ON diffuse.jobs (created_at, id) WHERE state IN ('queued', 'running');
