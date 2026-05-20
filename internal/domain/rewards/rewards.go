// Package rewards owns Brexit Points (currency BXP).
// Points are modeled as a separate ledger from the double-entry money
// ledger for simplicity; same shape, different table. Every settled
// card transaction triggers an Earn call; redemptions debit the
// balance. The whole engine is in-house.
package rewards

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// EarnRule grants points at `MultiplierBPS / 100` per dollar within a
// category. Category "" is the default fallback.
type EarnRule struct {
	ID            string
	CustomerID    ids.CustomerID
	Name          string
	Category      string
	MultiplierBPS int
	Active        bool
	CreatedAt     time.Time
}

// LedgerEntry is one point movement.
type LedgerEntry struct {
	ID         int64
	CustomerID ids.CustomerID
	Delta      money.Money // positive = earn, negative = redeem; currency is BXP
	Reason     string
	RelatedID  string
	CreatedAt  time.Time
}

// ErrNotFound for Get.
var ErrNotFound = errors.New("rewards: not found")

// Engine couples the earn rules with the points ledger.
type Engine struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewEngine returns an Engine.
func NewEngine(pool *pgxpool.Pool, clk clock.Clock) *Engine {
	if clk == nil {
		clk = clock.System{}
	}
	return &Engine{pool: pool, clock: clk}
}

// CreateRule persists a new earn rule.
func (e *Engine) CreateRule(ctx context.Context, customerID ids.CustomerID, name, category string, multiplierBPS int) (*EarnRule, error) {
	r := &EarnRule{
		ID:         ids.New(ids.Prefix("rer")),
		CustomerID: customerID, Name: name, Category: category,
		MultiplierBPS: multiplierBPS, Active: true, CreatedAt: e.clock.Now(),
	}
	const q = `
		INSERT INTO rewards_earn_rules (id, customer_id, name, category, multiplier_bps, active, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`
	if _, err := e.pool.Exec(ctx, q, r.ID, string(r.CustomerID), r.Name, r.Category,
		r.MultiplierBPS, r.Active, r.CreatedAt); err != nil {
		return nil, fmt.Errorf("rewards: create rule: %w", err)
	}
	return r, nil
}

// ListRules returns active earn rules for the customer.
func (e *Engine) ListRules(ctx context.Context, customerID ids.CustomerID) ([]EarnRule, error) {
	const q = `
		SELECT id, customer_id, name, category, multiplier_bps, active, created_at
		  FROM rewards_earn_rules WHERE customer_id = $1 AND active = true
		 ORDER BY multiplier_bps DESC
	`
	rows, err := e.pool.Query(ctx, q, string(customerID))
	if err != nil {
		return nil, fmt.Errorf("rewards: list rules: %w", err)
	}
	defer rows.Close()
	var out []EarnRule
	for rows.Next() {
		var r EarnRule
		if err := rows.Scan(&r.ID, &r.CustomerID, &r.Name, &r.Category,
			&r.MultiplierBPS, &r.Active, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("rewards: scan rule: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// EarnForTransaction credits points for a settled card transaction. The
// amount is in USD-minor (cents); the multiplier is BPS, so the points
// granted = floor(amount * multiplierBPS / 10000). Default rule (1x)
// applies when no category-specific rule matches.
func (e *Engine) EarnForTransaction(ctx context.Context, customerID ids.CustomerID, amountMinor int64, category string, transactionID string) (*LedgerEntry, error) {
	rules, err := e.ListRules(ctx, customerID)
	if err != nil {
		return nil, err
	}
	multiplier := 100 // 1x default
	for _, r := range rules {
		if r.Category != "" && strings.EqualFold(r.Category, category) {
			multiplier = r.MultiplierBPS
			break
		}
		if r.Category == "" && multiplier == 100 {
			multiplier = r.MultiplierBPS
		}
	}
	points := (amountMinor * int64(multiplier)) / 10_000
	if points <= 0 {
		points = 0
	}
	return e.record(ctx, customerID, points, "earn_card_txn:"+transactionID, transactionID)
}

// Redeem debits points against a balance. Returns an error when the
// balance would go negative.
func (e *Engine) Redeem(ctx context.Context, customerID ids.CustomerID, points int64, sku string) (*LedgerEntry, error) {
	if points <= 0 {
		return nil, fmt.Errorf("rewards: redeem amount must be positive")
	}
	bal, err := e.Balance(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if bal.Minor() < points {
		return nil, fmt.Errorf("rewards: insufficient balance: have %d, need %d", bal.Minor(), points)
	}
	return e.record(ctx, customerID, -points, "redeem:catalog:"+sku, sku)
}

// Balance returns the current points balance.
func (e *Engine) Balance(ctx context.Context, customerID ids.CustomerID) (money.Money, error) {
	var sum int64
	err := e.pool.QueryRow(ctx,
		`SELECT coalesce(sum(delta_minor), 0)::bigint FROM rewards_ledger WHERE customer_id = $1`,
		string(customerID)).Scan(&sum)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return money.Money{}, fmt.Errorf("rewards: balance: %w", err)
	}
	return money.New(sum, money.BXP), nil
}

// ListLedger returns ledger entries newest first.
func (e *Engine) ListLedger(ctx context.Context, customerID ids.CustomerID, limit int) ([]LedgerEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	const q = `
		SELECT id, customer_id, delta_minor, reason, related_id, created_at
		  FROM rewards_ledger WHERE customer_id = $1
		 ORDER BY created_at DESC LIMIT $2
	`
	rows, err := e.pool.Query(ctx, q, string(customerID), limit)
	if err != nil {
		return nil, fmt.Errorf("rewards: list ledger: %w", err)
	}
	defer rows.Close()
	var out []LedgerEntry
	for rows.Next() {
		var l LedgerEntry
		var delta int64
		if err := rows.Scan(&l.ID, &l.CustomerID, &delta, &l.Reason, &l.RelatedID, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("rewards: scan ledger: %w", err)
		}
		l.Delta = money.New(delta, money.BXP)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (e *Engine) record(ctx context.Context, customerID ids.CustomerID, delta int64, reason, relatedID string) (*LedgerEntry, error) {
	const q = `
		INSERT INTO rewards_ledger (customer_id, delta_minor, reason, related_id, created_at)
		VALUES ($1,$2,$3,$4,$5) RETURNING id
	`
	now := e.clock.Now()
	l := &LedgerEntry{
		CustomerID: customerID, Delta: money.New(delta, money.BXP),
		Reason: reason, RelatedID: relatedID, CreatedAt: now,
	}
	if err := e.pool.QueryRow(ctx, q, string(customerID), delta, reason, relatedID, now).Scan(&l.ID); err != nil {
		return nil, fmt.Errorf("rewards: record: %w", err)
	}
	return l, nil
}
