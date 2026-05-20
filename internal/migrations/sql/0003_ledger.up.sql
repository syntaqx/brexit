-- 0003_ledger.up.sql
-- The in-house ledger: double-entry, multi-entity, currency-typed.
-- Authoritative for all monetary state; vendor sub-ledgers reconcile against
-- it. See AGENTS.md §12.1.

CREATE TABLE ledger_accounts (
    id              text PRIMARY KEY,
    legal_entity_id text NOT NULL REFERENCES legal_entities(id),
    type            text NOT NULL CHECK (type IN ('asset','liability','equity','revenue','expense')),
    normal_side     text NOT NULL CHECK (normal_side IN ('debit','credit')),
    currency        text NOT NULL,
    name            text NOT NULL,
    external_ref    text,
    closed_at       timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ledger_accounts_entity_idx ON ledger_accounts (legal_entity_id);
CREATE UNIQUE INDEX ledger_accounts_external_ref_idx
    ON ledger_accounts (legal_entity_id, external_ref)
    WHERE external_ref IS NOT NULL;

CREATE TABLE ledger_transactions (
    id              text PRIMARY KEY,
    legal_entity_id text NOT NULL REFERENCES legal_entities(id),
    type            text NOT NULL CHECK (type IN (
        'auth','capture','refund','fee','transfer','intercompany','adjustment'
    )),
    status          text NOT NULL CHECK (status IN ('pending','posted','voided')),
    external_ref    text,
    memo            text,
    occurred_at     timestamptz NOT NULL DEFAULT now(),
    posted_at       timestamptz,
    voided_at       timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ledger_transactions_entity_idx ON ledger_transactions (legal_entity_id);
CREATE UNIQUE INDEX ledger_transactions_external_ref_idx
    ON ledger_transactions (legal_entity_id, external_ref)
    WHERE external_ref IS NOT NULL;

CREATE TABLE ledger_entries (
    id              text PRIMARY KEY,
    transaction_id  text NOT NULL REFERENCES ledger_transactions(id) ON DELETE CASCADE,
    account_id      text NOT NULL REFERENCES ledger_accounts(id),
    side            text NOT NULL CHECK (side IN ('debit','credit')),
    amount_minor    bigint NOT NULL CHECK (amount_minor > 0),
    currency        text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ledger_entries_txn_idx     ON ledger_entries (transaction_id);
CREATE INDEX ledger_entries_account_idx ON ledger_entries (account_id);

CREATE TABLE ledger_holds (
    id              text PRIMARY KEY,
    account_id      text NOT NULL REFERENCES ledger_accounts(id),
    amount_minor    bigint NOT NULL CHECK (amount_minor > 0),
    currency        text NOT NULL,
    status          text NOT NULL CHECK (status IN ('active','cleared','expired','voided')),
    external_ref    text,
    placed_at       timestamptz NOT NULL DEFAULT now(),
    cleared_at      timestamptz,
    expires_at      timestamptz,
    cleared_txn_id  text REFERENCES ledger_transactions(id)
);

CREATE INDEX ledger_holds_account_active_idx
    ON ledger_holds (account_id)
    WHERE status = 'active';
CREATE UNIQUE INDEX ledger_holds_external_ref_idx
    ON ledger_holds (account_id, external_ref)
    WHERE external_ref IS NOT NULL;

-- Materialized projection of (posted_minor, hold_minor) per account.
-- The migrator seeds a row when an account is created. Hot-path code takes
-- SELECT ... FOR UPDATE on this row to serialize concurrent holds against
-- the same account; concurrent writes against different accounts proceed in
-- parallel.
CREATE TABLE ledger_account_balances (
    account_id      text PRIMARY KEY REFERENCES ledger_accounts(id) ON DELETE CASCADE,
    currency        text NOT NULL,
    posted_minor    bigint NOT NULL DEFAULT 0,
    hold_minor      bigint NOT NULL DEFAULT 0,
    updated_at      timestamptz NOT NULL DEFAULT now()
);
