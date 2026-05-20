// Package authdecisions persists every authorization decision the
// hot-path engine produces. The fraud queue (Sudo /ops/fraud) and
// per-card transaction history read from this table. The auth engine
// writes here asynchronously after returning the decision to the
// acquirer, so writing this table is not part of the < 100ms p99
// budget - but the rows are durable evidence of every approve/decline.
package authdecisions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Decision is the persisted record of one Authorize call.
type Decision struct {
	ID              int64
	DecidedAt       time.Time
	CardID          ids.CardID
	CardExternalID  string
	CardholderID    ids.UserID
	LegalEntityID   ids.LegalEntityID
	CustomerID      ids.CustomerID
	AmountMinor     int64
	Currency        string
	MerchantName    string
	MerchantMCC     string
	MerchantCountry string
	Decision        string // "approve" | "decline"
	DeclineReason   string
	PolicyMatch     string
	FraudScore      int
	HoldID          ids.HoldID
	LatencyUS       int64
	ExternalRef     string
	Idempotent      bool
	ReviewState     string
	ReviewedBy      ids.OperatorID
	ReviewedAt      *time.Time
}

// Store wraps the auth_decisions table.
type Store struct{ pool *pgxpool.Pool }

// New constructs a Store.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// ErrNotFound is returned when a decision id doesn't resolve.
var ErrNotFound = errors.New("authdecisions: not found")

// Write inserts a decision row. Best-effort: callers should log and
// continue on error rather than failing the request that produced
// the decision.
func (s *Store) Write(ctx context.Context, d Decision) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO auth_decisions (
			card_id, card_external_id, cardholder_id, legal_entity_id, customer_id,
			amount_minor, currency, merchant_name, merchant_mcc, merchant_country,
			decision, decline_reason, policy_match, fraud_score, hold_id,
			latency_us, external_ref, idempotent
		) VALUES (
			NULLIF($1,''), $2, NULLIF($3,''), NULLIF($4,''), NULLIF($5,''),
			$6, $7, NULLIF($8,''), NULLIF($9,''), NULLIF($10,''),
			$11, NULLIF($12,''), NULLIF($13,''), $14, NULLIF($15,''),
			$16, NULLIF($17,''), $18
		) RETURNING id
	`, string(d.CardID), d.CardExternalID, string(d.CardholderID),
		string(d.LegalEntityID), string(d.CustomerID),
		d.AmountMinor, d.Currency, d.MerchantName, d.MerchantMCC, d.MerchantCountry,
		d.Decision, d.DeclineReason, d.PolicyMatch, d.FraudScore, string(d.HoldID),
		d.LatencyUS, d.ExternalRef, d.Idempotent,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("authdecisions: insert: %w", err)
	}
	return id, nil
}

// ListFilter narrows List.
type ListFilter struct {
	Decision   string // "approve" | "decline" | ""
	MinScore   int
	CustomerID ids.CustomerID
	CardID     ids.CardID
	Untriaged  bool // declines without a review_state
	Since      time.Time
	Limit      int
}

// List returns matching decisions newest-first.
func (s *Store) List(ctx context.Context, f ListFilter) ([]Decision, error) {
	args := make([]any, 0, 6)
	where := ""
	add := func(c string, v any) {
		args = append(args, v)
		clause := fmt.Sprintf("%s = $%d", c, len(args))
		if where == "" {
			where = " WHERE " + clause
		} else {
			where += " AND " + clause
		}
	}
	if f.Decision != "" {
		add("decision", f.Decision)
	}
	if f.MinScore > 0 {
		args = append(args, f.MinScore)
		clause := fmt.Sprintf("fraud_score >= $%d", len(args))
		if where == "" {
			where = " WHERE " + clause
		} else {
			where += " AND " + clause
		}
	}
	if f.CustomerID != "" {
		add("customer_id", string(f.CustomerID))
	}
	if f.CardID != "" {
		add("card_id", string(f.CardID))
	}
	if f.Untriaged {
		clause := "decision = 'decline' AND review_state IS NULL"
		if where == "" {
			where = " WHERE " + clause
		} else {
			where += " AND " + clause
		}
	}
	if !f.Since.IsZero() {
		args = append(args, f.Since)
		clause := fmt.Sprintf("decided_at >= $%d", len(args))
		if where == "" {
			where = " WHERE " + clause
		} else {
			where += " AND " + clause
		}
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)
	q := `
		SELECT id, decided_at, COALESCE(card_id,''), card_external_id,
		       COALESCE(cardholder_id,''), COALESCE(legal_entity_id,''),
		       COALESCE(customer_id,''), amount_minor, currency,
		       COALESCE(merchant_name,''), COALESCE(merchant_mcc,''),
		       COALESCE(merchant_country,''), decision,
		       COALESCE(decline_reason,''), COALESCE(policy_match,''),
		       COALESCE(fraud_score,0), COALESCE(hold_id,''),
		       latency_us, COALESCE(external_ref,''), idempotent,
		       COALESCE(review_state,''), COALESCE(reviewed_by,''), reviewed_at
		FROM auth_decisions` + where + fmt.Sprintf(`
		ORDER BY decided_at DESC LIMIT $%d`, len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("authdecisions: list: %w", err)
	}
	defer rows.Close()
	out := make([]Decision, 0, limit)
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// Get returns one decision by id.
func (s *Store) Get(ctx context.Context, id int64) (*Decision, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, decided_at, COALESCE(card_id,''), card_external_id,
		       COALESCE(cardholder_id,''), COALESCE(legal_entity_id,''),
		       COALESCE(customer_id,''), amount_minor, currency,
		       COALESCE(merchant_name,''), COALESCE(merchant_mcc,''),
		       COALESCE(merchant_country,''), decision,
		       COALESCE(decline_reason,''), COALESCE(policy_match,''),
		       COALESCE(fraud_score,0), COALESCE(hold_id,''),
		       latency_us, COALESCE(external_ref,''), idempotent,
		       COALESCE(review_state,''), COALESCE(reviewed_by,''), reviewed_at
		FROM auth_decisions WHERE id = $1
	`, id)
	d, err := scan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

// SetReview marks a decision as confirmed_fraud / false_positive /
// dismissed by an operator. Idempotent.
func (s *Store) SetReview(ctx context.Context, id int64, state string, by ids.OperatorID) error {
	switch state {
	case "confirmed_fraud", "false_positive", "dismissed":
	default:
		return fmt.Errorf("authdecisions: invalid review state %q", state)
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE auth_decisions
		SET review_state = $2, reviewed_by = NULLIF($3,''), reviewed_at = now()
		WHERE id = $1
	`, id, state, string(by))
	if err != nil {
		return fmt.Errorf("authdecisions: set review: %w", err)
	}
	return nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scan(row scannable) (*Decision, error) {
	var d Decision
	var cardID, cardholder, entity, customer, holdID, externalRef, reviewState, reviewedBy string
	if err := row.Scan(&d.ID, &d.DecidedAt, &cardID, &d.CardExternalID,
		&cardholder, &entity, &customer, &d.AmountMinor, &d.Currency,
		&d.MerchantName, &d.MerchantMCC, &d.MerchantCountry, &d.Decision,
		&d.DeclineReason, &d.PolicyMatch, &d.FraudScore, &holdID,
		&d.LatencyUS, &externalRef, &d.Idempotent,
		&reviewState, &reviewedBy, &d.ReviewedAt); err != nil {
		return nil, err
	}
	d.CardID = ids.CardID(cardID)
	d.CardholderID = ids.UserID(cardholder)
	d.LegalEntityID = ids.LegalEntityID(entity)
	d.CustomerID = ids.CustomerID(customer)
	d.HoldID = ids.HoldID(holdID)
	d.ExternalRef = externalRef
	d.ReviewState = reviewState
	d.ReviewedBy = ids.OperatorID(reviewedBy)
	return &d, nil
}
