-- Tenancy core: customers, legal entities, users, memberships, operators.
-- See AGENTS.md §5 for the conceptual model. This migration also sets up
-- the customer_adapter_config table consulted by the AdapterRouter.

CREATE TABLE IF NOT EXISTS customers (
    id                  text PRIMARY KEY,
    legal_name          text NOT NULL,
    primary_domain      text,
    lifecycle_stage     text NOT NULL DEFAULT 'prospect',
    underwriting_tier   text,
    credit_limit_minor  bigint,
    credit_currency     text,
    account_owner_id    text,
    health_score        int,
    annual_revenue_band text,
    employee_count_band text,
    customer_since      date,
    arr_minor_units     bigint,
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS legal_entities (
    id                  text PRIMARY KEY,
    customer_id         text NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    parent_entity_id    text REFERENCES legal_entities(id),
    legal_name          text NOT NULL,
    dba                 text,
    entity_type         text NOT NULL,
    tax_id_encrypted    bytea,
    state_of_formation  text,
    country             text NOT NULL,
    address             jsonb,
    industry_naics      text,
    is_primary          boolean NOT NULL DEFAULT false,
    status              text NOT NULL DEFAULT 'active',
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS legal_entities_customer_idx ON legal_entities(customer_id);

CREATE TABLE IF NOT EXISTS users (
    id                  text PRIMARY KEY,
    workos_user_id      text UNIQUE,
    email               text NOT NULL,
    first_name          text,
    last_name           text,
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS users_email_idx ON users (lower(email));

CREATE TABLE IF NOT EXISTS memberships (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    user_id         text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    customer_role   text NOT NULL,
    status          text NOT NULL DEFAULT 'active',
    invited_by      text REFERENCES users(id),
    invited_at      timestamptz,
    accepted_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, user_id)
);

CREATE TABLE IF NOT EXISTS entity_access (
    id              text PRIMARY KEY,
    membership_id   text NOT NULL REFERENCES memberships(id) ON DELETE CASCADE,
    legal_entity_id text NOT NULL REFERENCES legal_entities(id) ON DELETE CASCADE,
    entity_role     text NOT NULL,
    granted_by      text REFERENCES users(id),
    granted_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (membership_id, legal_entity_id)
);

CREATE TABLE IF NOT EXISTS operators (
    id                  text PRIMARY KEY,
    workos_operator_id  text UNIQUE,
    email               text NOT NULL,
    name                text NOT NULL,
    roles               text[] NOT NULL DEFAULT ARRAY[]::text[],
    active              boolean NOT NULL DEFAULT true,
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS customer_adapter_config (
    customer_id     text NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    capability      text NOT NULL,
    adapter_id      text NOT NULL,
    reason          text,
    set_by_operator text REFERENCES operators(id),
    set_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, capability)
);
