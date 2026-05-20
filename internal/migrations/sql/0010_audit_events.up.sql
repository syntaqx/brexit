-- audit_events captures durable, append-only operator + system activity
-- across the platform. Every cross-tenant operator read should write a
-- row here per AGENTS.md §5.4; domain workflows (e.g. cards.issued)
-- emit events for high-signal lifecycle transitions so the operator
-- timeline on a customer record is complete without scraping logs.
--
-- The schema is deliberately wide and loosely typed: actor_type +
-- actor_id covers operators, users, and the system; subject_type +
-- subject_id covers whatever entity the event is about. payload is a
-- jsonb blob so workers don't need a schema migration for every new
-- event shape. Strict typing belongs in the API/UI layer, not here.
--
-- Tenant ids are stored as text (matching the §5.5 prefixed-id scheme
-- that the rest of the schema uses — customers.id, legal_entities.id,
-- etc. are all text). Intentionally not FK'd: audit rows must outlive
-- their subjects after cascading deletes so the operator timeline stays
-- complete.

CREATE TABLE audit_events (
    id           bigserial    PRIMARY KEY,
    occurred_at  timestamptz  NOT NULL DEFAULT now(),

    actor_type   text         NOT NULL CHECK (actor_type IN ('operator', 'user', 'system')),
    actor_id     text,                                  -- operator id, user id, or worker name
    customer_id  text,
    legal_entity_id text,

    subject_type text         NOT NULL,                 -- 'card', 'application', 'transaction', etc.
    subject_id   text         NOT NULL,                 -- string for cross-id-prefix flexibility
    event_type   text         NOT NULL,                 -- 'cards.issued', 'application.approved', etc.

    payload      jsonb        NOT NULL DEFAULT '{}'::jsonb,
    request_id   text                                   -- correlates to API/webhook RequestID middleware
);

CREATE INDEX audit_events_customer_idx  ON audit_events (customer_id, occurred_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX audit_events_subject_idx   ON audit_events (subject_type, subject_id, occurred_at DESC);
CREATE INDEX audit_events_actor_idx     ON audit_events (actor_type, actor_id, occurred_at DESC) WHERE actor_id IS NOT NULL;
CREATE INDEX audit_events_event_type_idx ON audit_events (event_type, occurred_at DESC);
