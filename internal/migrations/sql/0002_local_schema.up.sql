-- The local.* schema holds simulated state for local adapter implementations
-- (see AGENTS.md §6.8). Domain code never touches these tables directly;
-- only the corresponding local adapter does, via its capability port.

CREATE SCHEMA IF NOT EXISTS local;

CREATE TABLE IF NOT EXISTS local.cards (
    id                text PRIMARY KEY,
    external_id       text NOT NULL UNIQUE,
    cardholder_id     text NOT NULL,
    legal_entity_id   text NOT NULL,
    type              text NOT NULL,
    status            text NOT NULL,
    pan_encrypted     bytea NOT NULL,
    last4             text NOT NULL,
    brand             text NOT NULL,
    limit_minor       bigint NOT NULL,
    limit_currency    text NOT NULL,
    nickname          text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS local_cards_entity_idx     ON local.cards(legal_entity_id);
CREATE INDEX IF NOT EXISTS local_cards_cardholder_idx ON local.cards(cardholder_id);

CREATE TABLE IF NOT EXISTS local.bank_accounts (
    id              text PRIMARY KEY,
    institution     text,
    account_type    text,
    balance_minor   bigint NOT NULL DEFAULT 0,
    currency        text NOT NULL DEFAULT 'USD',
    routing         text,
    account_number  text,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS local.kyc_inquiries (
    id              text PRIMARY KEY,
    person_data     jsonb,
    result          text,
    documents       jsonb,
    completed_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);
