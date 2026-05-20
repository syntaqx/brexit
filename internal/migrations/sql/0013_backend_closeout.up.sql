-- Backend completeness: auth decisions queue + cases + CRM + merchants.
-- See AGENTS.md §12.2 (fraud queue), §14 (Sudo Ops + CRM), §12.3 (merchant
-- enrichment). One migration keeps the "pre-UI backend close-out" landing
-- atomic; if any single CREATE fails the whole migration rolls back.

-- ---------------------------------------------------------------------------
-- auth_decisions: durable record of every authorization decision the
-- hot path produced. The fraud queue reads from here; the engine
-- writes asynchronously (best-effort) so the auth budget is preserved.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS auth_decisions (
    id              bigserial PRIMARY KEY,
    decided_at      timestamptz NOT NULL DEFAULT now(),
    card_id         text,
    card_external_id text NOT NULL,
    cardholder_id   text,
    legal_entity_id text,
    customer_id     text,
    amount_minor    bigint NOT NULL,
    currency        text NOT NULL,
    merchant_name   text,
    merchant_mcc    text,
    merchant_country text,
    decision        text NOT NULL CHECK (decision IN ('approve','decline')),
    decline_reason  text,
    policy_match    text,
    fraud_score     int,
    hold_id         text,
    latency_us      bigint NOT NULL DEFAULT 0,
    external_ref    text,
    idempotent      boolean NOT NULL DEFAULT false,
    -- Operator triage state. NULL = untriaged.
    review_state    text CHECK (review_state IN ('confirmed_fraud','false_positive','dismissed')),
    reviewed_by     text REFERENCES operators(id),
    reviewed_at     timestamptz
);
CREATE INDEX IF NOT EXISTS auth_decisions_decided_at_idx ON auth_decisions(decided_at DESC);
CREATE INDEX IF NOT EXISTS auth_decisions_card_idx ON auth_decisions(card_id, decided_at DESC);
CREATE INDEX IF NOT EXISTS auth_decisions_customer_idx ON auth_decisions(customer_id, decided_at DESC);
CREATE INDEX IF NOT EXISTS auth_decisions_review_idx
    ON auth_decisions(decided_at DESC)
    WHERE decision = 'decline' AND review_state IS NULL;

-- ---------------------------------------------------------------------------
-- cases / case_events: Sudo support ticket model per AGENTS.md §14.5.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS cases (
    id                          text PRIMARY KEY,
    customer_id                 text NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    subject                     text NOT NULL,
    status                      text NOT NULL DEFAULT 'open'
                                CHECK (status IN ('open','pending','resolved','closed')),
    priority                    text NOT NULL DEFAULT 'normal'
                                CHECK (priority IN ('low','normal','high','urgent')),
    category                    text NOT NULL DEFAULT 'general',
    assigned_to                 text REFERENCES operators(id),
    related_transaction_id      text,
    related_card_id             text,
    sla_first_response_at       timestamptz,
    sla_resolved_at             timestamptz,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now(),
    closed_at                   timestamptz
);
CREATE INDEX IF NOT EXISTS cases_customer_idx ON cases(customer_id, created_at DESC);
CREATE INDEX IF NOT EXISTS cases_assigned_idx ON cases(assigned_to, status);
CREATE INDEX IF NOT EXISTS cases_status_idx ON cases(status, priority);

CREATE TABLE IF NOT EXISTS case_events (
    id          bigserial PRIMARY KEY,
    case_id     text NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    actor_type  text NOT NULL CHECK (actor_type IN ('operator','user','system')),
    actor_id    text,
    event_type  text NOT NULL,
    body        text,
    metadata    jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS case_events_case_idx ON case_events(case_id, created_at);

-- ---------------------------------------------------------------------------
-- CRM substrate per AGENTS.md §14.5: company_records, contacts,
-- activities, pipeline_stages, pipeline_transitions.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS company_records (
    customer_id         text PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    lifecycle_stage     text NOT NULL DEFAULT 'prospect',
    health_score        int,
    health_score_at     timestamptz,
    nps_score           int,
    last_qbr_at         timestamptz,
    next_qbr_at         timestamptz,
    churn_risk_factors  text[] NOT NULL DEFAULT ARRAY[]::text[],
    custom_fields       jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS contacts (
    id                  text PRIMARY KEY,
    customer_id         text REFERENCES customers(id) ON DELETE CASCADE,
    email               text NOT NULL,
    first_name          text,
    last_name           text,
    title               text,
    phone               text,
    is_primary          boolean NOT NULL DEFAULT false,
    is_decision_maker   boolean NOT NULL DEFAULT false,
    source              text,
    owner_id            text REFERENCES operators(id),
    custom_fields       jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS contacts_customer_idx ON contacts(customer_id);
CREATE INDEX IF NOT EXISTS contacts_email_idx ON contacts(lower(email));

CREATE TABLE IF NOT EXISTS activities (
    id              text PRIMARY KEY,
    customer_id     text REFERENCES customers(id) ON DELETE CASCADE,
    contact_id      text REFERENCES contacts(id) ON DELETE SET NULL,
    operator_id     text NOT NULL REFERENCES operators(id),
    type            text NOT NULL,
    direction       text,
    subject         text,
    body            text,
    outcome         text,
    scheduled_at    timestamptz,
    completed_at    timestamptz,
    metadata        jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS activities_customer_idx ON activities(customer_id, created_at DESC);
CREATE INDEX IF NOT EXISTS activities_operator_idx ON activities(operator_id, created_at DESC);

CREATE TABLE IF NOT EXISTS pipeline_stages (
    id          text PRIMARY KEY,
    name        text UNIQUE NOT NULL,
    category    text NOT NULL,
    position    int NOT NULL,
    is_won      boolean NOT NULL DEFAULT false,
    is_lost     boolean NOT NULL DEFAULT false
);

CREATE TABLE IF NOT EXISTS pipeline_transitions (
    id              text PRIMARY KEY,
    customer_id     text NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    from_stage_id   text REFERENCES pipeline_stages(id),
    to_stage_id     text NOT NULL REFERENCES pipeline_stages(id),
    operator_id     text REFERENCES operators(id),
    reason          text,
    occurred_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS pipeline_transitions_customer_idx ON pipeline_transitions(customer_id, occurred_at DESC);

-- Seed the default pipeline. Operators can add/edit via the Sudo CRM.
INSERT INTO pipeline_stages (id, name, category, position, is_won, is_lost) VALUES
    ('pip_lead',         'lead',         'prospect',  10, false, false),
    ('pip_qualified',    'qualified',    'prospect',  20, false, false),
    ('pip_demo',         'demo_booked',  'evaluation',30, false, false),
    ('pip_underwriting', 'underwriting', 'evaluation',40, false, false),
    ('pip_won',          'won',          'customer',  90, true,  false),
    ('pip_lost',         'lost',         'closed',    99, false, true)
ON CONFLICT (id) DO NOTHING;

-- ---------------------------------------------------------------------------
-- merchants / merchant_aliases: in-house merchant enrichment per §12.3.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS merchants (
    id              text PRIMARY KEY,
    canonical_name  text NOT NULL,
    logo_url        text,
    category        text,
    primary_mcc     text,
    country         text,
    risk_score      int NOT NULL DEFAULT 0,
    parent_id       text REFERENCES merchants(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS merchants_canonical_idx ON merchants(lower(canonical_name));

CREATE TABLE IF NOT EXISTS merchant_aliases (
    id              bigserial PRIMARY KEY,
    merchant_id     text NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    descriptor      text NOT NULL,
    -- 'exact' learned from a confirmed match; 'seed' seeded; 'operator'
    -- added via Sudo enrichment review.
    source          text NOT NULL DEFAULT 'exact',
    confidence      real NOT NULL DEFAULT 1.0,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (descriptor)
);
CREATE INDEX IF NOT EXISTS merchant_aliases_merchant_idx ON merchant_aliases(merchant_id);

-- Seed a tiny canonical merchant set so the local adapter has signal
-- to work with on day one. Real seed loads 500-1000 top US merchants.
INSERT INTO merchants (id, canonical_name, category, primary_mcc, country, risk_score) VALUES
    ('mer_aws',         'Amazon Web Services',  'software',       '7372', 'US',  5),
    ('mer_figma',       'Figma',                'software',       '7372', 'US',  5),
    ('mer_united',      'United Airlines',      'travel',         '4511', 'US', 10),
    ('mer_wholefoods',  'Whole Foods Market',   'grocery',        '5411', 'US',  5),
    ('mer_bluebottle',  'Blue Bottle Coffee',   'food',           '5814', 'US',  5),
    ('mer_stripe',      'Stripe',               'software',       '7372', 'US',  5),
    ('mer_slack',       'Slack',                'software',       '7372', 'US',  5)
ON CONFLICT (id) DO NOTHING;

INSERT INTO merchant_aliases (merchant_id, descriptor, source) VALUES
    ('mer_aws',        'aws billing',                   'seed'),
    ('mer_aws',        'amazon web services',           'seed'),
    ('mer_figma',      'figma inc',                     'seed'),
    ('mer_figma',      'figma',                         'seed'),
    ('mer_united',     'united airlines',               'seed'),
    ('mer_united',     'united airline web',            'seed'),
    ('mer_wholefoods', 'whole foods market',            'seed'),
    ('mer_wholefoods', 'wholefds',                      'seed'),
    ('mer_bluebottle', 'blue bottle coffee',            'seed'),
    ('mer_stripe',     'stripe',                        'seed'),
    ('mer_slack',      'slack technologies',            'seed')
ON CONFLICT (descriptor) DO NOTHING;
