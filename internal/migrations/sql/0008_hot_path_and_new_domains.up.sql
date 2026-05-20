-- 0008_hot_path_and_new_domains.up.sql
--
-- Adds the persistent state for:
--   1. The auth hot path's velocity store (velocity_events).
--   2. The new product-engine domains: underwriting decisions,
--      approval requests, budgets, vendors, expenses, bills, rewards
--      ledger.
--
-- Every table is multi-tenant-aware (customer_id and/or legal_entity_id
-- columns) so RLS can clamp scope when the policy layer ships. None of
-- the new schema touches local.* — the local adapters can simulate
-- these flows by writing directly to these "real" tables, the same way
-- the in-house ledger works.

-- ---- velocity events --------------------------------------------------
-- Append-only event log written fire-and-forget by the auth engine
-- after every Authorize call. Read with windowed COUNT/SUM by the
-- fraud and policy engines. Eventually displaced by Redis sorted sets
-- for sub-5ms reads; the schema stays as the historical record.

CREATE TABLE velocity_events (
    id              bigserial PRIMARY KEY,
    card_id         text NOT NULL,
    cardholder_id   text NOT NULL,
    amount_minor    bigint NOT NULL,
    currency        text NOT NULL,
    merchant_mcc    text NOT NULL DEFAULT '',
    approved        boolean NOT NULL,
    occurred_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX velocity_events_card_time     ON velocity_events (card_id, occurred_at DESC);
CREATE INDEX velocity_events_holder_time   ON velocity_events (cardholder_id, occurred_at DESC);

-- ---- underwriting decisions ------------------------------------------

CREATE TABLE underwriting_decisions (
    id                  text PRIMARY KEY,
    customer_id         text NOT NULL,
    legal_entity_id     text NOT NULL,
    tier                text NOT NULL,          -- A | B | C | D | decline
    approved_limit_minor bigint NOT NULL,
    currency            text NOT NULL DEFAULT 'USD',
    factors             jsonb NOT NULL DEFAULT '{}'::jsonb,
    reasoning           text NOT NULL DEFAULT '',
    decided_at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX underwriting_decisions_customer ON underwriting_decisions (customer_id, decided_at DESC);

-- ---- approvals --------------------------------------------------------
-- The local adapter persists pending approval requests here; the
-- Temporal-backed adapter (when wired) will also project decisions back
-- to this table so the operator console has a single read model.

CREATE TABLE approval_requests (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL,
    legal_entity_id text NOT NULL,
    kind            text NOT NULL,              -- spend | bill | vendor_change | limit_change
    subject_id      text NOT NULL DEFAULT '',   -- e.g. transaction id, bill id
    requested_by    text NOT NULL DEFAULT '',
    amount_minor    bigint NOT NULL DEFAULT 0,
    currency        text NOT NULL DEFAULT 'USD',
    note            text NOT NULL DEFAULT '',
    status          text NOT NULL DEFAULT 'pending', -- pending | approved | denied | expired
    decided_by      text NOT NULL DEFAULT '',
    decided_at      timestamptz,
    reason          text NOT NULL DEFAULT '',
    expires_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX approval_requests_status ON approval_requests (status, created_at DESC);
CREATE INDEX approval_requests_customer ON approval_requests (customer_id, created_at DESC);

-- ---- budgets ----------------------------------------------------------

CREATE TABLE budgets (
    id              text PRIMARY KEY,
    legal_entity_id text NOT NULL,
    name            text NOT NULL,
    period          text NOT NULL,              -- monthly | quarterly | yearly | rolling_30d
    limit_minor     bigint NOT NULL,
    currency        text NOT NULL DEFAULT 'USD',
    category        text NOT NULL DEFAULT '',   -- mcc_group, "software", "travel", etc.
    owner_id        text NOT NULL DEFAULT '',
    active          boolean NOT NULL DEFAULT true,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX budgets_entity ON budgets (legal_entity_id, active);

-- ---- vendors ----------------------------------------------------------
-- Distinct from accounting.Vendor (which is the QBO sync record) and
-- from contacts (CRM). vendors here are spend-domain — the entities
-- bills get paid to.

CREATE TABLE spend_vendors (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL,
    legal_entity_id text NOT NULL,
    name            text NOT NULL,
    email           text NOT NULL DEFAULT '',
    tax_id_encrypted bytea,
    payment_method  text NOT NULL DEFAULT 'check', -- check | ach | wire | card | virtual_card
    routing         text NOT NULL DEFAULT '',
    account_number  text NOT NULL DEFAULT '',
    address         jsonb NOT NULL DEFAULT '{}'::jsonb,
    default_gl_account text NOT NULL DEFAULT '',
    status          text NOT NULL DEFAULT 'active',
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX spend_vendors_entity ON spend_vendors (legal_entity_id, status);

-- ---- expenses ---------------------------------------------------------

CREATE TABLE expenses (
    id                  text PRIMARY KEY,
    customer_id         text NOT NULL,
    legal_entity_id     text NOT NULL,
    submitted_by        text NOT NULL,
    amount_minor        bigint NOT NULL,
    currency            text NOT NULL DEFAULT 'USD',
    merchant_name       text NOT NULL DEFAULT '',
    merchant_mcc        text NOT NULL DEFAULT '',
    occurred_at         timestamptz NOT NULL,
    description         text NOT NULL DEFAULT '',
    category            text NOT NULL DEFAULT '',
    receipt_object_key  text NOT NULL DEFAULT '',
    transaction_id      text NOT NULL DEFAULT '', -- ledger transaction this matches
    status              text NOT NULL DEFAULT 'submitted', -- submitted | needs_receipt | approved | rejected | reimbursed
    approval_id         text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX expenses_entity_status ON expenses (legal_entity_id, status, created_at DESC);
CREATE INDEX expenses_submitter ON expenses (submitted_by, created_at DESC);

-- ---- bills ------------------------------------------------------------

CREATE TABLE bills (
    id                  text PRIMARY KEY,
    customer_id         text NOT NULL,
    legal_entity_id     text NOT NULL,
    vendor_id           text NOT NULL DEFAULT '',
    invoice_number      text NOT NULL DEFAULT '',
    amount_minor        bigint NOT NULL,
    currency            text NOT NULL DEFAULT 'USD',
    issued_at           timestamptz,
    due_at              timestamptz,
    description         text NOT NULL DEFAULT '',
    source              text NOT NULL DEFAULT 'upload',  -- upload | email | api
    document_object_key text NOT NULL DEFAULT '',
    ocr_result          jsonb NOT NULL DEFAULT '{}'::jsonb,
    status              text NOT NULL DEFAULT 'draft', -- draft | pending_approval | scheduled | paid | cancelled
    approval_id         text NOT NULL DEFAULT '',
    scheduled_pay_at    timestamptz,
    paid_at             timestamptz,
    payment_method      text NOT NULL DEFAULT 'check',
    payment_reference   text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX bills_entity_status ON bills (legal_entity_id, status, due_at);

-- ---- rewards ----------------------------------------------------------
-- Points-as-currency: every customer has a points balance. Earn rules
-- credit the balance, redemptions debit it. We model the ledger entries
-- separately here (rather than reusing the in-house double-entry ledger)
-- for simplicity in the prototype — same shape, different table.

CREATE TABLE rewards_earn_rules (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL,
    name            text NOT NULL,
    category        text NOT NULL DEFAULT '',     -- mcc group; '' = default
    multiplier_bps  int NOT NULL,                  -- basis points: 100 = 1x, 500 = 5x
    active          boolean NOT NULL DEFAULT true,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX rewards_earn_rules_customer ON rewards_earn_rules (customer_id, active);

CREATE TABLE rewards_ledger (
    id              bigserial PRIMARY KEY,
    customer_id     text NOT NULL,
    delta_minor     bigint NOT NULL,               -- positive = earn, negative = redeem
    reason          text NOT NULL,                 -- "earn_card_txn:txn_abc" | "redeem:catalog:travel-100"
    related_id      text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX rewards_ledger_customer ON rewards_ledger (customer_id, created_at DESC);
