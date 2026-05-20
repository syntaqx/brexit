// Package budgets owns the spend-budget read/write model. Budgets are
// entity-scoped, period-based caps that the policy engine can read to
// produce `budget_remaining` rule decisions in the auth hot path.
package budgets

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// Period buckets reset every N units of time. "rolling_30d" is a
// trailing window, not a calendar reset, so policy reads need to know
// which kind to evaluate against.
type Period string

const (
	PeriodMonthly   Period = "monthly"
	PeriodQuarterly Period = "quarterly"
	PeriodYearly    Period = "yearly"
	PeriodRolling30 Period = "rolling_30d"
)

// Budget is the entity-scoped spend cap.
type Budget struct {
	ID            ids.BudgetID
	LegalEntityID ids.LegalEntityID
	Name          string
	Period        Period
	Limit         money.Money
	Category      string // mcc group; "" means all
	OwnerID       string
	Active        bool
	CreatedAt     time.Time
}

// CreateRequest input for Store.Create.
type CreateRequest struct {
	LegalEntityID ids.LegalEntityID
	Name          string
	Period        Period
	Limit         money.Money
	Category      string
	OwnerID       string
}

// ErrNotFound for Get.
var ErrNotFound = errors.New("budgets: not found")

// Store is the budgets persistence layer.
type Store struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewStore returns a Store.
func NewStore(pool *pgxpool.Pool, clk clock.Clock) *Store {
	if clk == nil {
		clk = clock.System{}
	}
	return &Store{pool: pool, clock: clk}
}

// Create persists a new active budget.
func (s *Store) Create(ctx context.Context, req CreateRequest) (*Budget, error) {
	b := &Budget{
		ID: ids.NewBudgetID(), LegalEntityID: req.LegalEntityID,
		Name: req.Name, Period: req.Period, Limit: req.Limit,
		Category: req.Category, OwnerID: req.OwnerID,
		Active: true, CreatedAt: s.clock.Now(),
	}
	const q = `
		INSERT INTO budgets (id, legal_entity_id, name, period, limit_minor,
		                     currency, category, owner_id, active, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	`
	if _, err := s.pool.Exec(ctx, q,
		string(b.ID), string(b.LegalEntityID), b.Name, string(b.Period),
		b.Limit.Minor(), string(b.Limit.Currency()), b.Category, b.OwnerID,
		b.Active, b.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("budgets: create: %w", err)
	}
	return b, nil
}

// Get returns a budget by ID.
func (s *Store) Get(ctx context.Context, id ids.BudgetID) (*Budget, error) {
	const q = `
		SELECT id, legal_entity_id, name, period, limit_minor, currency,
		       category, owner_id, active, created_at
		  FROM budgets WHERE id = $1
	`
	b := &Budget{}
	var amount int64
	var cur string
	err := s.pool.QueryRow(ctx, q, string(id)).Scan(
		&b.ID, &b.LegalEntityID, &b.Name, &b.Period, &amount, &cur,
		&b.Category, &b.OwnerID, &b.Active, &b.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("budgets: get: %w", err)
	}
	b.Limit = money.New(amount, money.Currency(cur))
	return b, nil
}

// ListByEntity returns active budgets for the entity.
func (s *Store) ListByEntity(ctx context.Context, entityID ids.LegalEntityID) ([]Budget, error) {
	const q = `
		SELECT id, legal_entity_id, name, period, limit_minor, currency,
		       category, owner_id, active, created_at
		  FROM budgets WHERE legal_entity_id = $1 AND active = true
		 ORDER BY created_at DESC
	`
	rows, err := s.pool.Query(ctx, q, string(entityID))
	if err != nil {
		return nil, fmt.Errorf("budgets: list: %w", err)
	}
	defer rows.Close()
	var out []Budget
	for rows.Next() {
		var b Budget
		var amount int64
		var cur string
		if err := rows.Scan(&b.ID, &b.LegalEntityID, &b.Name, &b.Period, &amount, &cur,
			&b.Category, &b.OwnerID, &b.Active, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("budgets: scan: %w", err)
		}
		b.Limit = money.New(amount, money.Currency(cur))
		out = append(out, b)
	}
	return out, rows.Err()
}

// Deactivate marks a budget inactive. Idempotent.
func (s *Store) Deactivate(ctx context.Context, id ids.BudgetID) error {
	_, err := s.pool.Exec(ctx, `UPDATE budgets SET active = false WHERE id = $1`, string(id))
	if err != nil {
		return fmt.Errorf("budgets: deactivate: %w", err)
	}
	return nil
}
