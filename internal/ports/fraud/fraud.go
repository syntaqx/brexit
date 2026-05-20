// Package fraud is the capability port for real-time fraud decisioning
// on the authorization hot path. Per §12.2, the production engine
// scores against velocity counters, cardholder behavioral baselines,
// merchant risk, and network-wide signals; the prototype's local
// adapter implements a defensible feature-based scorer that's enough to
// exercise the call site and produce explainable decisions.
//
// The contract is: Score returns a Result on every call (never panics
// on missing data) and Errors are reserved for true infrastructure
// failures. The auth engine treats infrastructure errors as "skip"
// - fraud must never decline a transaction because Redis is down.
package fraud

import (
	"context"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// Decision is the outcome of fraud scoring.
type Decision string

const (
	DecisionApprove Decision = "approve"
	DecisionReview  Decision = "review"  // approve + queue for operator
	DecisionDecline Decision = "decline" // network-level decline
)

// ScoreRequest is the input to Scorer.Score.
type ScoreRequest struct {
	CardID          ids.CardID
	CardholderID    ids.UserID
	LegalEntityID   ids.LegalEntityID
	Amount          money.Money
	MerchantName    string
	MerchantMCC     string
	MerchantCountry string
	OccurredAt      time.Time
}

// Signal is one feature that contributed to a score, kept for operator
// explainability.
type Signal struct {
	Name   string
	Weight int // signed contribution to the final 0-100 score
	Detail string
}

// Result is the output of Scorer.Score.
type Result struct {
	Decision Decision
	Score    int      // 0-100, higher = riskier
	Signals  []Signal // top contributors (sorted by absolute weight)
	Reason   string   // short human summary of the primary signal
}

// Scorer is the fraud port.
type Scorer interface {
	Score(ctx context.Context, req ScoreRequest) (*Result, error)
}
