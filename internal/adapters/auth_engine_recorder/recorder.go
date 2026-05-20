// Package authdecisionrecorder bridges the auth_engine's decision
// hook to the persistent auth_decisions store. The engine calls
// Record in a background goroutine after returning to the acquirer;
// failures here are logged and swallowed so a transient Postgres
// blip cannot stall the hot path.
package authdecisionrecorder

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/domain/auth_engine"
	"github.com/syntaqx/brexit/internal/domain/authdecisions"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Recorder implements auth_engine.DecisionRecorder backed by an
// authdecisions.Store. The customer_id is resolved by joining the
// card's owning legal entity to customers; for an unresolved card,
// the row is still written with whatever IDs are available.
type Recorder struct {
	pool  *pgxpool.Pool
	store *authdecisions.Store
	log   *slog.Logger
}

// New constructs a Recorder.
func New(pool *pgxpool.Pool, store *authdecisions.Store, log *slog.Logger) *Recorder {
	if log == nil {
		log = slog.Default()
	}
	return &Recorder{pool: pool, store: store, log: log}
}

var _ auth_engine.DecisionRecorder = (*Recorder)(nil)

// Record translates an AuthRequest + AuthResult into a Decision row.
func (r *Recorder) Record(ctx context.Context, req auth_engine.AuthRequest, result *auth_engine.AuthResult) {
	if r == nil || r.store == nil || result == nil {
		return
	}
	d := authdecisions.Decision{
		CardExternalID:  req.CardExternalID,
		AmountMinor:     req.Amount.Minor(),
		Currency:        string(req.Amount.Currency()),
		MerchantName:    req.Merchant.Name,
		MerchantMCC:     req.Merchant.MCC,
		MerchantCountry: req.Merchant.Country,
		Decision:        string(result.Decision),
		DeclineReason:   string(result.DeclineReason),
		PolicyMatch:     result.PolicyMatch,
		FraudScore:      result.FraudScore,
		HoldID:          result.HoldID,
		LatencyUS:       result.Latency.Microseconds(),
		ExternalRef:     req.ExternalRef,
		Idempotent:      result.Idempotent,
	}
	if result.Card != nil {
		d.CardID = result.Card.ID
		d.CardholderID = result.Card.CardholderID
		d.LegalEntityID = result.Card.LegalEntityID
		// Look up the owning customer by entity. Best-effort: a card
		// without a resolvable customer still gets a row, the fraud
		// queue just won't be able to filter by customer.
		if r.pool != nil && result.Card.LegalEntityID != "" {
			var customer string
			err := r.pool.QueryRow(ctx,
				`SELECT customer_id FROM legal_entities WHERE id = $1`,
				string(result.Card.LegalEntityID)).Scan(&customer)
			if err == nil {
				d.CustomerID = ids.CustomerID(customer)
			} else if err != pgx.ErrNoRows {
				r.log.WarnContext(ctx, "auth decision: customer lookup failed",
					"error", err, "entity", result.Card.LegalEntityID)
			}
		}
	}
	if _, err := r.store.Write(ctx, d); err != nil {
		r.log.WarnContext(ctx, "auth decision: write failed",
			"error", err, "external_ref", req.ExternalRef)
	}
}
