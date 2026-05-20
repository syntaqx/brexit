// Package velocity records and queries card transaction velocity
// counters used by the policy and fraud engines. The
// target backend is Redis sorted sets for sub-5ms reads; for the
// prototype we use a Postgres-backed event log so the same API works
// with zero infrastructure. Swap is a one-file change in this package.
//
// The contract is sliding-window: callers ask "how many authorizations
// of this kind have occurred in the last N seconds" and get a count or
// amount sum back. Records are written fire-and-forget by the auth
// engine after a decision so the hot path never blocks on velocity
// bookkeeping.
package velocity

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

// Event is a single authorization event recorded for velocity tracking.
type Event struct {
	CardID       ids.CardID
	CardholderID ids.UserID
	Amount       money.Money
	MerchantMCC  string
	OccurredAt   time.Time
	Approved     bool
}

// Window is a (count, amount) snapshot over a time window.
type Window struct {
	Count       int
	AmountMinor int64
	Currency    money.Currency
}

// Counter is the velocity store interface. The Postgres implementation
// is the only one today; a Redis sorted-set implementation will land
// later behind the same interface.
type Counter interface {
	// Record stores an event. Must be safe to call from the hot path
	// (caller invokes in a goroutine; errors are logged, not returned).
	Record(ctx context.Context, e Event) error

	// CardWindow returns the (count, amount) of authorizations against
	// the given card within the trailing window.
	CardWindow(ctx context.Context, cardID ids.CardID, window time.Duration) (Window, error)

	// CardholderWindow returns the same but scoped to the cardholder
	// across all their cards. Used by the fraud engine for behavioral
	// baselines.
	CardholderWindow(ctx context.Context, cardholderID ids.UserID, window time.Duration) (Window, error)
}

// PostgresCounter is the Postgres-backed implementation. It writes to
// the `velocity_events` table and reads with a windowed COUNT/SUM.
type PostgresCounter struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewPostgres returns a PostgresCounter. clk may be nil (defaults to
// clock.System).
func NewPostgres(pool *pgxpool.Pool, clk clock.Clock) *PostgresCounter {
	if clk == nil {
		clk = clock.System{}
	}
	return &PostgresCounter{pool: pool, clock: clk}
}

// Record persists an authorization event. The hot path calls this in a
// goroutine; failure here must never decline an auth.
func (c *PostgresCounter) Record(ctx context.Context, e Event) error {
	if e.OccurredAt.IsZero() {
		e.OccurredAt = c.clock.Now()
	}
	const q = `
		INSERT INTO velocity_events
			(card_id, cardholder_id, amount_minor, currency, merchant_mcc, approved, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`
	_, err := c.pool.Exec(ctx, q,
		string(e.CardID), string(e.CardholderID),
		e.Amount.Minor(), string(e.Amount.Currency()),
		e.MerchantMCC, e.Approved, e.OccurredAt,
	)
	if err != nil {
		return fmt.Errorf("velocity: record: %w", err)
	}
	return nil
}

// CardWindow returns the count and amount sum over the trailing window
// for a single card.
func (c *PostgresCounter) CardWindow(ctx context.Context, cardID ids.CardID, window time.Duration) (Window, error) {
	cutoff := c.clock.Now().Add(-window)
	const q = `
		SELECT count(*)::int,
		       coalesce(sum(amount_minor), 0)::bigint,
		       coalesce(max(currency), '')
		  FROM velocity_events
		 WHERE card_id = $1
		   AND occurred_at >= $2
		   AND approved = true
	`
	var w Window
	var cur string
	err := c.pool.QueryRow(ctx, q, string(cardID), cutoff).Scan(&w.Count, &w.AmountMinor, &cur)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Window{}, fmt.Errorf("velocity: card window: %w", err)
	}
	if cur != "" {
		w.Currency = money.Currency(cur)
	}
	return w, nil
}

// CardholderWindow returns the count and amount sum over the trailing
// window across every card belonging to the cardholder.
func (c *PostgresCounter) CardholderWindow(ctx context.Context, cardholderID ids.UserID, window time.Duration) (Window, error) {
	cutoff := c.clock.Now().Add(-window)
	const q = `
		SELECT count(*)::int,
		       coalesce(sum(amount_minor), 0)::bigint,
		       coalesce(max(currency), '')
		  FROM velocity_events
		 WHERE cardholder_id = $1
		   AND occurred_at >= $2
		   AND approved = true
	`
	var w Window
	var cur string
	err := c.pool.QueryRow(ctx, q, string(cardholderID), cutoff).Scan(&w.Count, &w.AmountMinor, &cur)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Window{}, fmt.Errorf("velocity: cardholder window: %w", err)
	}
	if cur != "" {
		w.Currency = money.Currency(cur)
	}
	return w, nil
}

// Noop is a Counter that records nothing and returns zero windows.
// Useful in tests and when the velocity table doesn't exist yet.
type Noop struct{}

func (Noop) Record(context.Context, Event) error { return nil }
func (Noop) CardWindow(context.Context, ids.CardID, time.Duration) (Window, error) {
	return Window{}, nil
}
func (Noop) CardholderWindow(context.Context, ids.UserID, time.Duration) (Window, error) {
	return Window{}, nil
}
