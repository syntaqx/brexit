-- 0015: per-user notifications inbox.
--
-- Backs the bell icon in the customer app and the operator console.
-- This is the persistent record of every in-product notification a
-- principal has received; outbound email/SMS dispatch is unrelated and
-- already covered by ports/notifications.
--
-- Recipients are referenced by user_id OR operator_id (one or the
-- other, never both). customer_id is denormalized so the customer-app
-- inbox can be scoped without an extra join through memberships.
--
-- "category" is a free-form bucket so the UI can color-code (approval,
-- card, expense, fraud, …); "severity" mirrors the rest of the
-- platform's enums (info/success/warning/danger).

CREATE TABLE IF NOT EXISTS notification_inbox (
    id               bigserial PRIMARY KEY,
    user_id          text,
    operator_id      text,
    customer_id      text,
    category         text NOT NULL,
    severity         text NOT NULL DEFAULT 'info',
    subject          text NOT NULL,
    body             text,
    link_href        text,
    related_subject  text,
    related_id       text,
    metadata         jsonb NOT NULL DEFAULT '{}'::jsonb,
    read_at          timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((user_id IS NOT NULL) <> (operator_id IS NOT NULL)),
    CHECK (severity IN ('info','success','warning','danger'))
);

CREATE INDEX IF NOT EXISTS notification_inbox_user_idx
    ON notification_inbox (user_id, created_at DESC) WHERE user_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS notification_inbox_operator_idx
    ON notification_inbox (operator_id, created_at DESC) WHERE operator_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS notification_inbox_user_unread_idx
    ON notification_inbox (user_id) WHERE read_at IS NULL AND user_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS notification_inbox_operator_unread_idx
    ON notification_inbox (operator_id) WHERE read_at IS NULL AND operator_id IS NOT NULL;
