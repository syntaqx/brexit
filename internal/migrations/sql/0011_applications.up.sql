-- 0011_applications.up.sql
--
-- Onboarding applications: the state machine that takes a prospect
-- from "signed up" to "first card issued". Each row is one customer's
-- application; the saga workers in internal/domain/onboarding advance
-- it through KYC → KYB → bank link → underwrite → provision, or park
-- it in 'review' / 'declined' if a step fails.
--
-- step_outcomes is an append-only JSON log of each step's result
-- (decision + reason + vendor inquiry id), so the operator console
-- can render a step-by-step timeline without joining a separate
-- table. The summary row plus the audit_events stream is enough for
-- the prototype's needs; a full per-step normalized table is a clean
-- refactor when the operator UX demands richer queries.

CREATE TABLE applications (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL,
    legal_entity_id text,
    primary_user_id text,

    -- Top-level lifecycle: created → kyc → kyb → bank_link →
    -- underwrite → provision → provisioned. 'review' parks at
    -- whatever step raised the flag; 'declined' is terminal.
    status          text NOT NULL DEFAULT 'created' CHECK (status IN (
        'created', 'kyc', 'kyb', 'bank_link',
        'underwrite', 'provision', 'provisioned', 'review', 'declined'
    )),

    -- The step the saga is currently working on. NULL once
    -- terminal (provisioned / declined).
    current_step    text CHECK (current_step IN (
        'kyc', 'kyb', 'bank_link', 'underwrite', 'provision'
    )),

    -- Append-only per-step outcome log. Each entry:
    --   { "step": "kyc", "decision": "approved",
    --     "reason": "...", "vendor_id": "...", "at": "2026-..." }
    step_outcomes   jsonb NOT NULL DEFAULT '[]'::jsonb,

    -- The approved credit limit (minor units) populated by the
    -- underwrite step; NULL if not yet underwritten or declined.
    credit_limit_minor bigint,
    credit_currency text DEFAULT 'USD',

    -- Reason for review/declined; NULL otherwise.
    decline_reason  text,

    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX applications_customer_idx       ON applications (customer_id);
CREATE INDEX applications_status_idx         ON applications (status);
CREATE INDEX applications_current_step_idx   ON applications (current_step) WHERE current_step IS NOT NULL;
