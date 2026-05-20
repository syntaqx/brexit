// Package auth_engine is Brexit's synchronous authorization decision
// pipeline - the card-auth "hot path". It receives a card-network
// authorization request (typically forwarded from a vendor webhook in
// cmd/webhooks), resolves the card to its ledger funding account, runs
// the decision pipeline, and either places a ledger hold (approve) or
// returns a decline reason without touching the ledger.
//
// The engine is deliberately allocation-light and free of network I/O on
// the success path beyond the ledger PlaceHold call. Future hot-path
// concerns (fraud scoring, policy evaluation, velocity counters) plug in
// here at the locations marked with TODO(hotpath) below; the entry point
// stays Authorize(ctx, AuthRequest) so callers don't need to change.
package auth_engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/platform/velocity"
	"github.com/syntaqx/brexit/internal/ports/cards"
	"github.com/syntaqx/brexit/internal/ports/fraud"
	"github.com/syntaqx/brexit/internal/ports/policy"
)

// Decision is the binary outcome of an authorization request. Future
// values (step-up, approve-with-review) are deliberately left out of v1
// so callers can switch exhaustively without surprise.
type Decision string

const (
	DecisionApprove Decision = "approve"
	DecisionDecline Decision = "decline"
)

// DeclineReason is the machine-readable reason an authorization was
// declined. Values map roughly to the ISO 8583 / Visa decline-code
// taxonomy but stay in our own namespace so the engine isn't coupled to
// any one network. Human-readable text lives at the API boundary.
type DeclineReason string

const (
	DeclineCardNotFound      DeclineReason = "card_not_found"
	DeclineCardNotActive     DeclineReason = "card_not_active"
	DeclineNoFundingAccount  DeclineReason = "no_funding_account"
	DeclineCurrencyMismatch  DeclineReason = "currency_mismatch"
	DeclineInsufficientFunds DeclineReason = "insufficient_funds"
	DeclineAmountNotPositive DeclineReason = "amount_not_positive"
	DeclinePolicy            DeclineReason = "policy"
	DeclineApprovalRequired  DeclineReason = "approval_required"
	DeclineFraud             DeclineReason = "fraud"
	DeclineVelocityExceeded  DeclineReason = "velocity_exceeded"
	DeclineInternalError     DeclineReason = "internal_error"
)

// VelocityCaps configures the per-card hot-path velocity caps. Zero
// disables a cap. Caps are evaluated against approved authorizations in
// the trailing window.
type VelocityCaps struct {
	// PerMinuteCount declines when the card already has N approved
	// authorizations in the last 60 seconds.
	PerMinuteCount int
	// DailyAmountMinor declines when the card's approved authorizations
	// over the last 24h plus the requested amount would exceed this cap.
	DailyAmountMinor int64
}

// MerchantInfo carries the vendor-supplied descriptor for a transaction.
// All fields are optional from the engine's perspective; fraud + policy
// engines will lean on them once they land.
type MerchantInfo struct {
	Name    string
	MCC     string
	Country string
}

// AuthRequest is the input to Engine.Authorize.
type AuthRequest struct {
	// CardExternalID is the adapter-side card token (Lithic, local). Auth
	// webhooks arrive with this rather than a Brexit-side card ID.
	CardExternalID string

	Amount   money.Money
	Merchant MerchantInfo

	// ExternalRef is the vendor's authorization token. Used as the ledger
	// hold's external_ref so retries collapse to the same hold.
	ExternalRef string
}

// AuthResult is the output of Engine.Authorize. Declines are first-class
// results, not Go errors - the caller still needs to respond to the
// acquirer regardless. Errors from Authorize indicate the engine itself
// could not produce a decision (ledger unavailable, card lookup faulted,
// etc.); the caller should map those to a network-level decline.
type AuthResult struct {
	Decision      Decision
	DeclineReason DeclineReason
	HoldID        ids.HoldID    // populated on approve
	Card          *cards.Card   // populated when card was found
	Latency       time.Duration // wall-clock time from Authorize entry to return

	// PolicyMatch is the rule name that produced a policy decision (when
	// non-empty). Populated on both deny and require_approval outcomes.
	PolicyMatch string

	// FraudScore is the 0-100 score from the fraud engine. Populated
	// whenever the fraud engine ran (i.e. all paths past card resolution).
	FraudScore int

	// Idempotent is true when this result was returned for a vendor retry
	// of an already-approved authorization (same ExternalRef on the same
	// account). The HoldID is the original hold; no second hold was placed.
	Idempotent bool
}

// Approved reports whether the result is an approval. Sugar for callers.
func (r AuthResult) Approved() bool { return r.Decision == DecisionApprove }

// Engine is the configured authorization pipeline. Construct one per
// process and share across requests - it holds no per-request state.
type Engine struct {
	issuer   cards.Issuer
	ledger   *ledger.Store
	policy   policy.Engine    // optional; nil => skipped
	fraud    fraud.Scorer     // optional; nil => skipped
	velocity velocity.Counter // optional; nil => skipped
	caps     VelocityCaps
	clock    clock.Clock
	recorder DecisionRecorder // optional; nil => no async recording
}

// Options configures optional engine plug-ins. A nil Options is fine; in
// that case policy, fraud, and velocity are all skipped on the hot path.
type Options struct {
	Policy       policy.Engine
	Fraud        fraud.Scorer
	Velocity     velocity.Counter
	VelocityCaps VelocityCaps
	// Recorder, when set, receives each authorization decision after
	// the engine returns to the acquirer. Recording happens in a
	// background goroutine using context.Background so the hot path
	// is never blocked by the recorder.
	Recorder DecisionRecorder
}

// DecisionRecorder persists authorization decisions for the fraud
// queue and per-card history. Implementations should be best-effort
// (log + swallow errors) - the auth pipeline already returned to
// the acquirer before Record is called.
type DecisionRecorder interface {
	Record(ctx context.Context, req AuthRequest, result *AuthResult)
}

// New builds an Engine. clk may be nil (defaults to clock.System). For
// the policy/fraud plug-ins use NewWithOptions.
func New(issuer cards.Issuer, store *ledger.Store, clk clock.Clock) *Engine {
	return NewWithOptions(issuer, store, clk, Options{})
}

// NewWithOptions builds an Engine with optional plug-ins.
func NewWithOptions(issuer cards.Issuer, store *ledger.Store, clk clock.Clock, opts Options) *Engine {
	if clk == nil {
		clk = clock.System{}
	}
	return &Engine{
		issuer: issuer, ledger: store, clock: clk,
		policy: opts.Policy, fraud: opts.Fraud,
		velocity: opts.Velocity, caps: opts.VelocityCaps,
		recorder: opts.Recorder,
	}
}

// Authorize runs the hot-path decision pipeline. The contract:
//
//   - On any well-formed input it returns a non-nil *AuthResult and a nil
//     error, even when the decision is decline.
//   - It returns a non-nil error only when the engine couldn't make a
//     decision at all (DB unavailable, card lookup faulted with a
//     non-NotFound error). Callers should treat that as a network-level
//     decline upstream.
//   - It places a ledger hold on approve, keyed by AuthRequest.ExternalRef
//     so vendor retries of the same auth are idempotent (the second call
//     observes ErrDuplicateExternalRef and is treated as already-approved
//     for the same hold).
//
// Card metadata is cached at the cards.Issuer layer (see
// internal/adapters/cards/cached) so warm-path GetCardByExternalID
// reads stay sub-millisecond. The remaining hot-path read is the
// compiled policy rule set; once that lands behind its own L1 cache
// the synchronous decision path will be entirely cache-served on warm
// paths.
func (e *Engine) Authorize(ctx context.Context, req AuthRequest) (*AuthResult, error) {
	start := e.clock.Now()
	finalize := func(r *AuthResult) *AuthResult {
		r.Latency = e.clock.Now().Sub(start)
		if e.recorder != nil {
			go e.recorder.Record(context.Background(), req, r)
		}
		return r
	}

	if req.Amount.Minor() <= 0 {
		return finalize(&AuthResult{
			Decision: DecisionDecline, DeclineReason: DeclineAmountNotPositive,
		}), nil
	}

	card, err := e.issuer.GetCardByExternalID(ctx, req.CardExternalID)
	if err != nil {
		if errors.Is(err, cards.ErrNotFound) {
			return finalize(&AuthResult{
				Decision: DecisionDecline, DeclineReason: DeclineCardNotFound,
			}), nil
		}
		return nil, fmt.Errorf("auth_engine: card lookup: %w", err)
	}

	if card.Status != cards.CardStatusActive {
		return finalize(&AuthResult{
			Decision: DecisionDecline, DeclineReason: DeclineCardNotActive, Card: card,
		}), nil
	}
	if card.FundingAccountID == "" {
		return finalize(&AuthResult{
			Decision: DecisionDecline, DeclineReason: DeclineNoFundingAccount, Card: card,
		}), nil
	}
	if card.LimitCurrency != req.Amount.Currency() {
		return finalize(&AuthResult{
			Decision: DecisionDecline, DeclineReason: DeclineCurrencyMismatch, Card: card,
		}), nil
	}

	// Policy first - it's the cheapest check and the most likely to
	// produce a deterministic deny against a misconfigured spend rule.
	if e.policy != nil {
		pres, err := e.policy.Evaluate(ctx, policy.EvaluateRequest{
			CardID:          card.ID,
			CardholderID:    card.CardholderID,
			LegalEntityID:   card.LegalEntityID,
			Amount:          req.Amount,
			MerchantName:    req.Merchant.Name,
			MerchantMCC:     req.Merchant.MCC,
			MerchantCountry: req.Merchant.Country,
		})
		// Treat policy infra errors as "skip" - never decline because the
		// rules table is unreachable. Operators get the alert; cardholders
		// get their auth.
		if err == nil && pres != nil {
			switch pres.Decision {
			case policy.DecisionDeny:
				return finalize(&AuthResult{
					Decision: DecisionDecline, DeclineReason: DeclinePolicy,
					Card: card, PolicyMatch: pres.MatchedRule,
				}), nil
			case policy.DecisionRequireApproval:
				return finalize(&AuthResult{
					Decision: DecisionDecline, DeclineReason: DeclineApprovalRequired,
					Card: card, PolicyMatch: pres.MatchedRule,
				}), nil
			}
		}
	}

	// Fraud second - it's the most expensive check, so we only run it
	// once the cheaper deterministic rules have allowed.
	var fraudScore int
	if e.fraud != nil {
		fres, err := e.fraud.Score(ctx, fraud.ScoreRequest{
			CardID:          card.ID,
			CardholderID:    card.CardholderID,
			LegalEntityID:   card.LegalEntityID,
			Amount:          req.Amount,
			MerchantName:    req.Merchant.Name,
			MerchantMCC:     req.Merchant.MCC,
			MerchantCountry: req.Merchant.Country,
			OccurredAt:      e.clock.Now(),
		})
		if err == nil && fres != nil {
			fraudScore = fres.Score
			if fres.Decision == fraud.DecisionDecline {
				return finalize(&AuthResult{
					Decision: DecisionDecline, DeclineReason: DeclineFraud,
					Card: card, FraudScore: fraudScore,
				}), nil
			}
			// Review decisions still approve; the queueing happens async.
		}
	}

	// Velocity third - cheap O(1) Postgres aggregate today, sub-5ms
	// Redis sorted-set read once that adapter lands. We hard-decline on
	// configured caps before the ledger write so a card-testing burst
	// doesn't churn SELECT FOR UPDATE.
	if e.velocity != nil {
		if e.caps.PerMinuteCount > 0 {
			w, err := e.velocity.CardWindow(ctx, card.ID, time.Minute)
			if err == nil && w.Count >= e.caps.PerMinuteCount {
				_ = e.recordVelocity(ctx, card, req, false)
				return finalize(&AuthResult{
					Decision: DecisionDecline, DeclineReason: DeclineVelocityExceeded,
					Card: card, FraudScore: fraudScore,
				}), nil
			}
		}
		if e.caps.DailyAmountMinor > 0 {
			w, err := e.velocity.CardWindow(ctx, card.ID, 24*time.Hour)
			if err == nil && w.AmountMinor+req.Amount.Minor() > e.caps.DailyAmountMinor {
				_ = e.recordVelocity(ctx, card, req, false)
				return finalize(&AuthResult{
					Decision: DecisionDecline, DeclineReason: DeclineVelocityExceeded,
					Card: card, FraudScore: fraudScore,
				}), nil
			}
		}
	}

	hold, err := e.ledger.PlaceHold(ctx, ledger.PlaceHoldRequest{
		AccountID:   card.FundingAccountID,
		Amount:      req.Amount,
		ExternalRef: req.ExternalRef,
	})
	if err != nil {
		switch {
		case errors.Is(err, ledger.ErrDuplicateExternalRef):
			// Vendor retry of an already-approved auth. Resolve the
			// original hold and surface it as the idempotent reply.
			existing, lookupErr := e.ledger.GetHoldByExternalRef(ctx,
				card.FundingAccountID, req.ExternalRef)
			if lookupErr != nil {
				return nil, fmt.Errorf("auth_engine: idempotent lookup: %w", lookupErr)
			}
			return finalize(&AuthResult{
				Decision:   DecisionApprove,
				HoldID:     existing.ID,
				Card:       card,
				FraudScore: fraudScore,
				Idempotent: true,
			}), nil
		case errors.Is(err, ledger.ErrInsufficientFunds):
			return finalize(&AuthResult{
				Decision: DecisionDecline, DeclineReason: DeclineInsufficientFunds,
				Card: card, FraudScore: fraudScore,
			}), nil
		case errors.Is(err, ledger.ErrCurrencyMismatch):
			return finalize(&AuthResult{
				Decision: DecisionDecline, DeclineReason: DeclineCurrencyMismatch,
				Card: card, FraudScore: fraudScore,
			}), nil
		case errors.Is(err, ledger.ErrAccountNotFound):
			return finalize(&AuthResult{
				Decision: DecisionDecline, DeclineReason: DeclineNoFundingAccount,
				Card: card, FraudScore: fraudScore,
			}), nil
		}
		return nil, fmt.Errorf("auth_engine: place hold: %w", err)
	}

	_ = e.recordVelocity(ctx, card, req, true)
	return finalize(&AuthResult{
		Decision:   DecisionApprove,
		HoldID:     hold.ID,
		Card:       card,
		FraudScore: fraudScore,
	}), nil
}

// recordVelocity is the post-decision fire-and-forget call. Errors are
// swallowed: the auth decision has already been returned to the caller.
func (e *Engine) recordVelocity(ctx context.Context, card *cards.Card, req AuthRequest, approved bool) error {
	if e.velocity == nil {
		return nil
	}
	return e.velocity.Record(ctx, velocity.Event{
		CardID:       card.ID,
		CardholderID: card.CardholderID,
		Amount:       req.Amount,
		MerchantMCC:  req.Merchant.MCC,
		OccurredAt:   e.clock.Now(),
		Approved:     approved,
	})
}
