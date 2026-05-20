-- 0004_cards_funding.up.sql
-- Local cards adapter: link each issued card to a ledger funding account
-- (the asset/credit account that holds the card's balance). The column is
-- nullable for backward compatibility with rows created before this
-- migration; new cards always populate it.
ALTER TABLE local.cards
    ADD COLUMN funding_account_id text;
