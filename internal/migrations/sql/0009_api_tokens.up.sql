-- API tokens: opaque bearer tokens issued to a user, optionally scoped
-- to a single customer. The plaintext is shown once at issuance and
-- never stored; we keep a SHA-256 hash for O(1) lookup.
--
-- Operator tokens are stored in the same table with user_id NULL and
-- operator_id set. Exactly one of (user_id, operator_id) is non-NULL.

CREATE TABLE IF NOT EXISTS api_tokens (
    id              text PRIMARY KEY,
    token_hash      bytea NOT NULL UNIQUE,
    user_id         text REFERENCES users(id) ON DELETE CASCADE,
    operator_id     text REFERENCES operators(id) ON DELETE CASCADE,
    customer_scope  text REFERENCES customers(id) ON DELETE CASCADE,
    label           text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_used_at    timestamptz,
    revoked_at      timestamptz,
    CHECK ((user_id IS NOT NULL) <> (operator_id IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS api_tokens_user_idx ON api_tokens(user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS api_tokens_operator_idx ON api_tokens(operator_id) WHERE operator_id IS NOT NULL;
