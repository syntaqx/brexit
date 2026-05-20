-- 0005_policy_and_local_caps: adds policy rules table and local-schema
-- tables for banking, bank linking, and identity adapters. Keeping each
-- vendor's local state in its own table mirrors how the real vendors
-- partition their data, and lets the seed script populate plausible
-- demo state without touching the canonical domain tables.

-- Drop the placeholder local.* tables from 0002 — they were stubs from
-- the AGENTS.md §6.8 example and no adapter ever consumed them. The
-- replacements below carry the columns the banking + identity adapters
-- actually need.
DROP TABLE IF EXISTS local.bank_accounts;
DROP TABLE IF EXISTS local.kyc_inquiries;

-- Policy rules: evaluated in priority order, scoped by card / cardholder
-- / legal_entity / global. string_values is text[] for MCC lists,
-- country lists, etc.
CREATE TABLE policy_rules (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name              text NOT NULL,
    scope_type        text NOT NULL CHECK (scope_type IN ('card','cardholder','legal_entity','global')),
    scope_id          text NOT NULL DEFAULT '',
    kind              text NOT NULL,
    threshold_minor   bigint,
    string_values     text[],
    require_approval  boolean NOT NULL DEFAULT false,
    priority          int NOT NULL DEFAULT 100,
    created_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX policy_rules_scope_idx ON policy_rules (scope_type, scope_id, priority);

-- Local banking simulation: accounts + transfers, sized for demo use.
CREATE TABLE local.bank_accounts (
    id              text PRIMARY KEY,
    external_id     text NOT NULL UNIQUE,
    legal_entity_id text NOT NULL,
    status          text NOT NULL,
    routing_number  text NOT NULL,
    account_number  text NOT NULL,
    currency        text NOT NULL,
    nickname        text NOT NULL DEFAULT '',
    balance_minor   bigint NOT NULL DEFAULT 0,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE local.bank_transfers (
    id                  text PRIMARY KEY,
    external_id         text NOT NULL UNIQUE,
    account_id          text NOT NULL REFERENCES local.bank_accounts(id),
    direction           text NOT NULL CHECK (direction IN ('debit','credit')),
    amount_minor        bigint NOT NULL,
    currency            text NOT NULL,
    status              text NOT NULL,
    counterparty_name   text NOT NULL DEFAULT '',
    counterparty_route  text NOT NULL DEFAULT '',
    counterparty_acct   text NOT NULL DEFAULT '',
    memo                text NOT NULL DEFAULT '',
    external_ref        text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    settled_at          timestamptz
);

CREATE INDEX local_bank_transfers_account_idx ON local.bank_transfers (account_id, created_at DESC);

-- Local bank linking simulation: a tiny Plaid-shaped institution graph.
CREATE TABLE local.bank_links (
    id                  text PRIMARY KEY,
    external_id         text NOT NULL UNIQUE,
    customer_id         text NOT NULL,
    institution_name    text NOT NULL,
    account_name        text NOT NULL,
    account_type        text NOT NULL,
    mask                text NOT NULL,
    currency            text NOT NULL,
    available_minor     bigint NOT NULL DEFAULT 0,
    current_minor       bigint NOT NULL DEFAULT 0,
    linked_at           timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE local.bank_link_transactions (
    id            text PRIMARY KEY,
    link_id       text NOT NULL REFERENCES local.bank_links(id) ON DELETE CASCADE,
    occurred_at   timestamptz NOT NULL,
    amount_minor  bigint NOT NULL,
    currency      text NOT NULL,
    description   text NOT NULL,
    merchant_name text NOT NULL DEFAULT '',
    category      text NOT NULL DEFAULT '',
    pending       boolean NOT NULL DEFAULT false
);

CREATE INDEX local_bank_link_transactions_link_idx
    ON local.bank_link_transactions (link_id, occurred_at DESC);

-- Local link tokens — short-lived handles a frontend exchanges for a
-- public_token in the simulated Plaid flow.
CREATE TABLE local.bank_link_tokens (
    token         text PRIMARY KEY,
    customer_id   text NOT NULL,
    legal_entity_id text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);

-- Local identity simulation: KYC + KYB inquiries.
CREATE TABLE local.kyc_individual (
    id            text PRIMARY KEY,
    external_id   text NOT NULL UNIQUE,
    user_id       text NOT NULL,
    email         text NOT NULL,
    first_name    text NOT NULL,
    last_name     text NOT NULL,
    date_of_birth text NOT NULL DEFAULT '',
    address       text NOT NULL DEFAULT '',
    country       text NOT NULL DEFAULT '',
    result        text NOT NULL DEFAULT 'pending',
    reason        text NOT NULL DEFAULT '',
    documents     text[] NOT NULL DEFAULT '{}',
    created_at    timestamptz NOT NULL DEFAULT now(),
    completed_at  timestamptz
);

CREATE TABLE local.kyc_business (
    id                  text PRIMARY KEY,
    external_id         text NOT NULL UNIQUE,
    legal_entity_id     text NOT NULL,
    legal_name          text NOT NULL,
    tax_id              text NOT NULL DEFAULT '',
    state_of_formation  text NOT NULL DEFAULT '',
    country             text NOT NULL DEFAULT '',
    entity_type         text NOT NULL DEFAULT '',
    result              text NOT NULL DEFAULT 'pending',
    reason              text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    completed_at        timestamptz
);
