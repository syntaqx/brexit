-- 0007: accounting connections + local accounting state.
--
-- `accounting_connections` is the production-grade table: one row per
-- linked external GL realm for one customer. Tokens are stored
-- alongside expiry so the adapter can refresh proactively. This table
-- is consulted by both real and local adapters.
--
-- `local.accounting_entries` and `local.accounting_vendors` are the
-- pure-local mirrors so demos can render "synced to QBO" without any
-- vendor credentials in play.

CREATE TABLE IF NOT EXISTS accounting_connections (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id         text NOT NULL,
    vendor              text NOT NULL,
    realm_id            text NOT NULL,
    access_token        text NOT NULL,
    refresh_token       text NOT NULL,
    expires_at          timestamptz NOT NULL,
    extra               jsonb NOT NULL DEFAULT '{}'::jsonb,
    status              text NOT NULL DEFAULT 'active',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, vendor, realm_id)
);

CREATE INDEX IF NOT EXISTS accounting_connections_customer_idx
    ON accounting_connections (customer_id);

CREATE TABLE IF NOT EXISTS local.accounting_entries (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL,
    vendor          text NOT NULL,
    realm_id        text NOT NULL,
    brexit_id       text NOT NULL,
    external_id     text NOT NULL,
    entry_date      timestamptz NOT NULL,
    memo            text,
    currency        text NOT NULL,
    lines           jsonb NOT NULL,
    synced_at       timestamptz NOT NULL,
    UNIQUE (customer_id, vendor, brexit_id)
);

CREATE TABLE IF NOT EXISTS local.accounting_vendors (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL,
    vendor          text NOT NULL,
    realm_id        text NOT NULL,
    brexit_id       text NOT NULL,
    external_id     text NOT NULL,
    display_name    text NOT NULL,
    email           text,
    phone           text,
    tax_id          text,
    address         jsonb,
    primary_account text,
    synced_at       timestamptz NOT NULL,
    UNIQUE (customer_id, vendor, brexit_id)
);
