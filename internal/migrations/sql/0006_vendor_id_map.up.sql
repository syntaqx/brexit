-- 0006_vendor_id_map: cross-vendor ID mapping.
--
-- Each row maps a Brexit-side typed ID to a vendor-issued ID for a
-- given capability + vendor pairing. This is what lets the Increase
-- banking and Plaid bank_linking adapters look up "the Increase
-- account_id for ent_xyz" or "the Plaid access_token for lnk_abc".
--
-- The local adapters don't need this table — they store their IDs
-- inline. Vendor adapters write a row here on every Create call and
-- read it on every Get/List call.

CREATE TABLE vendor_id_map (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    capability  text NOT NULL,                    -- 'banking', 'bank_linking', 'identity', etc.
    vendor      text NOT NULL,                    -- 'increase', 'plaid', 'persona', 'lithic'
    brexit_id   text NOT NULL,                    -- e.g. 'bnk_xxx', 'lnk_xxx', 'kyc_xxx'
    vendor_id   text NOT NULL,                    -- e.g. 'account_xxx', 'access-sandbox-xxx'
    metadata    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (capability, vendor, brexit_id),
    UNIQUE (capability, vendor, vendor_id)
);

CREATE INDEX vendor_id_map_capability_idx ON vendor_id_map(capability, vendor);
