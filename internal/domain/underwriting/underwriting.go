// Package underwriting is the in-house credit decisioning engine. Per
// AGENTS.md it consumes bank-link signals (currently Plaid via the
// bank_linking port) plus application data and produces a tiered
// decision with explainable reasoning. The decision plus its factors
// land in `underwriting_decisions` so the operator console can present
// the full reasoning trail.
//
// The current scoring is a deterministic heuristic - the spec calls out
// the goal of upgrading to a learned model, but the decision-time API
// stays the same.
package underwriting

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

// Tier is the bucketed decision outcome.
type Tier string

const (
	TierA       Tier = "A"
	TierB       Tier = "B"
	TierC       Tier = "C"
	TierD       Tier = "D"
	TierDecline Tier = "decline"
)

// Factors is the structured snapshot of inputs that drove the decision.
type Factors struct {
	AvgBalanceMinor      int64   `json:"avg_balance_minor"`
	MinBalanceMinor      int64   `json:"min_balance_minor"`
	MonthlyInflowsMinor  int64   `json:"monthly_inflows_minor"`
	MonthlyOutflowsMinor int64   `json:"monthly_outflows_minor"`
	BurnMinor            int64   `json:"burn_minor"`
	RunwayMonths         float64 `json:"runway_months"`
	IndustryNAICS        string  `json:"industry_naics,omitempty"`
	IndustryMultiplier   float64 `json:"industry_multiplier"`
	StageMultiplier      float64 `json:"stage_multiplier"`
	RequestedLimitMinor  int64   `json:"requested_limit_minor"`
}

// Decision is the persisted outcome.
type Decision struct {
	ID                 ids.UnderwritingID
	CustomerID         ids.CustomerID
	LegalEntityID      ids.LegalEntityID
	Tier               Tier
	ApprovedLimitMinor int64
	Currency           money.Currency
	Factors            Factors
	Reasoning          string
	DecidedAt          time.Time
}

// Request is the input to Engine.Decide.
type Request struct {
	CustomerID          ids.CustomerID
	LegalEntityID       ids.LegalEntityID
	Factors             Factors
	RequestedLimitMinor int64
	Currency            money.Currency
}

// ErrNotFound for Get.
var ErrNotFound = errors.New("underwriting: not found")

// Engine couples the deterministic scorer with the persistence store.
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

// Decide runs the scoring formula, persists the
// decision, and returns it.
func (e *Engine) Decide(ctx context.Context, req Request) (*Decision, error) {
	f := req.Factors
	if f.IndustryMultiplier == 0 {
		f.IndustryMultiplier = 1.0
	}
	if f.StageMultiplier == 0 {
		f.StageMultiplier = 1.0
	}
	f.RequestedLimitMinor = req.RequestedLimitMinor

	// base_limit = min(avg_balance * 0.5, monthly_inflows * 1.0, runway_months * burn * 0.1)
	base := minInt64(
		int64(float64(f.AvgBalanceMinor)*0.5),
		f.MonthlyInflowsMinor,
		int64(f.RunwayMonths*float64(f.BurnMinor)*0.1),
	)
	adjusted := int64(float64(base) * f.IndustryMultiplier * f.StageMultiplier)
	// floor to $1000 (100000 minor units)
	adjusted = (adjusted / 100000) * 100000
	if adjusted < 0 {
		adjusted = 0
	}
	// cap at min(requested, $50,000)
	cap50k := int64(5_000_000)
	approved := adjusted
	if req.RequestedLimitMinor > 0 && req.RequestedLimitMinor < approved {
		approved = req.RequestedLimitMinor
	}
	if approved > cap50k {
		approved = cap50k
	}

	tier := classifyTier(f, approved)
	reasoning := buildReasoning(f, tier, approved)
	if tier == TierDecline {
		approved = 0
	}

	cur := req.Currency
	if cur == "" {
		cur = money.USD
	}

	d := &Decision{
		ID:                 ids.NewUnderwritingID(),
		CustomerID:         req.CustomerID,
		LegalEntityID:      req.LegalEntityID,
		Tier:               tier,
		ApprovedLimitMinor: approved,
		Currency:           cur,
		Factors:            f,
		Reasoning:          reasoning,
		DecidedAt:          e.clock.Now(),
	}

	const q = `
		INSERT INTO underwriting_decisions
			(id, customer_id, legal_entity_id, tier, approved_limit_minor,
			 currency, factors, reasoning, decided_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	`
	if _, err := e.pool.Exec(ctx, q,
		string(d.ID), string(d.CustomerID), string(d.LegalEntityID),
		string(d.Tier), d.ApprovedLimitMinor, string(d.Currency),
		d.Factors, d.Reasoning, d.DecidedAt,
	); err != nil {
		return nil, fmt.Errorf("underwriting: persist: %w", err)
	}
	return d, nil
}

// Get returns a previously decided underwriting decision by ID.
func (e *Engine) Get(ctx context.Context, id ids.UnderwritingID) (*Decision, error) {
	const q = `
		SELECT id, customer_id, legal_entity_id, tier, approved_limit_minor,
		       currency, factors, reasoning, decided_at
		  FROM underwriting_decisions WHERE id = $1
	`
	d := &Decision{}
	var cur string
	err := e.pool.QueryRow(ctx, q, string(id)).Scan(
		&d.ID, &d.CustomerID, &d.LegalEntityID, &d.Tier, &d.ApprovedLimitMinor,
		&cur, &d.Factors, &d.Reasoning, &d.DecidedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("underwriting: get: %w", err)
	}
	d.Currency = money.Currency(cur)
	return d, nil
}

// ListByCustomer returns the decision history for a customer, newest first.
func (e *Engine) ListByCustomer(ctx context.Context, customerID ids.CustomerID, limit int) ([]Decision, error) {
	if limit <= 0 {
		limit = 25
	}
	const q = `
		SELECT id, customer_id, legal_entity_id, tier, approved_limit_minor,
		       currency, factors, reasoning, decided_at
		  FROM underwriting_decisions
		 WHERE customer_id = $1
		 ORDER BY decided_at DESC LIMIT $2
	`
	rows, err := e.pool.Query(ctx, q, string(customerID), limit)
	if err != nil {
		return nil, fmt.Errorf("underwriting: list: %w", err)
	}
	defer rows.Close()
	var out []Decision
	for rows.Next() {
		var d Decision
		var cur string
		if err := rows.Scan(
			&d.ID, &d.CustomerID, &d.LegalEntityID, &d.Tier, &d.ApprovedLimitMinor,
			&cur, &d.Factors, &d.Reasoning, &d.DecidedAt,
		); err != nil {
			return nil, fmt.Errorf("underwriting: scan: %w", err)
		}
		d.Currency = money.Currency(cur)
		out = append(out, d)
	}
	return out, rows.Err()
}

func classifyTier(f Factors, approvedLimit int64) Tier {
	// Hard floor: <$50K avg balance and negative cashflow → decline.
	if f.AvgBalanceMinor < 5_000_000 && f.MonthlyInflowsMinor < f.MonthlyOutflowsMinor {
		return TierDecline
	}
	cashflow := f.MonthlyInflowsMinor - f.MonthlyOutflowsMinor
	switch {
	case f.AvgBalanceMinor > 100_000_000 && cashflow > 0 && f.RunwayMonths > 18:
		return TierA
	case f.AvgBalanceMinor > 25_000_000 && f.RunwayMonths > 12:
		return TierB
	case f.AvgBalanceMinor > 5_000_000 && f.RunwayMonths > 0:
		return TierC
	default:
		return TierD
	}
}

func buildReasoning(f Factors, tier Tier, approved int64) string {
	if tier == TierDecline {
		return fmt.Sprintf(
			"Declined: avg balance $%.0f below $50K floor with negative cash flow ($%.0f burn).",
			float64(f.AvgBalanceMinor)/100, float64(f.MonthlyOutflowsMinor-f.MonthlyInflowsMinor)/100,
		)
	}
	return fmt.Sprintf(
		"Tier %s: avg balance $%.0f, monthly inflows $%.0f, runway %.1f months. Approved $%.0f after industry (%.2fx) and stage (%.2fx) adjustments.",
		tier,
		float64(f.AvgBalanceMinor)/100,
		float64(f.MonthlyInflowsMinor)/100,
		f.RunwayMonths,
		float64(approved)/100,
		f.IndustryMultiplier, f.StageMultiplier,
	)
}

func minInt64(vals ...int64) int64 {
	if len(vals) == 0 {
		return 0
	}
	m := vals[0]
	for _, v := range vals[1:] {
		if v < m {
			m = v
		}
	}
	return m
}
