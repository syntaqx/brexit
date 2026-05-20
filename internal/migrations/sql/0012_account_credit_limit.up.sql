-- 0012_account_credit_limit.up.sql
-- Per-account credit limit, completing the §12.1 promise that
-- GetAvailableBalance is credit-limit-aware. The previous shape
-- (Available = Posted - Hold) only modeled debit-funded accounts; cards
-- backed by a credit line need Available = Posted + CreditLimit - Hold.
--
-- Default 0 means existing accounts behave exactly as before — only
-- accounts that the onboarding saga (or operator) opts in get a non-zero
-- limit. PlaceHold reads this column under SELECT ... FOR UPDATE so the
-- single-writer-per-account invariant still holds.

ALTER TABLE ledger_accounts
    ADD COLUMN IF NOT EXISTS credit_limit_minor bigint NOT NULL DEFAULT 0
        CHECK (credit_limit_minor >= 0);
