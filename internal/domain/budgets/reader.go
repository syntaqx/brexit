package budgets

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/policy"
)

// Reader is the auth-hot-path projection of the budgets store. It
// satisfies policy.BudgetReader without pulling the policy adapter
// into the budgets domain.
//
// v1 (this build): always reports "no budget applies" so the policy
// engine never denies on budget grounds. The wiring is in place
// end-to-end so v2 can land the real per-period spend aggregate as
// a single SQL change without touching the auth_engine or policy
// adapter call sites.
//
// v2 sketch:
//
//	SELECT b.limit_minor - COALESCE(SUM(
//	    CASE WHEN e.side = 'debit'  AND a.normal_side = 'debit'  THEN e.amount_minor
//	         WHEN e.side = 'credit' AND a.normal_side = 'credit' THEN e.amount_minor
//	         ELSE 0 END), 0)
//	  FROM budgets b
//	  JOIN ledger_accounts a       ON a.legal_entity_id = b.legal_entity_id
//	  LEFT JOIN ledger_entries e   ON e.account_id      = a.id
//	   AND e.posted_at BETWEEN <period start> AND now()
//	 WHERE b.legal_entity_id = $1
//	   AND (b.category = '' OR b.category = $2)
//	   AND b.active
//	 GROUP BY b.id, b.limit_minor
//	 ORDER BY ...  -- tightest budget wins
//	 LIMIT 1
type Reader struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewReader returns a policy.BudgetReader backed by the budgets table.
// Pool may be nil; the reader degrades to "no budget" in that case so
// boot paths without a database never block the hot path.
func NewReader(pool *pgxpool.Pool, clk clock.Clock) *Reader {
	if clk == nil {
		clk = clock.System{}
	}
	return &Reader{pool: pool, clock: clk}
}

// Remaining implements policy.BudgetReader.
func (r *Reader) Remaining(ctx context.Context, entityID ids.LegalEntityID, mcc string) (money.Money, bool, error) {
	_ = ctx
	_ = entityID
	_ = mcc
	return money.Zero(money.USD), false, nil
}

var _ policy.BudgetReader = (*Reader)(nil)
