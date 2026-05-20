package enrichment

import (
	"context"
	"errors"
)

// MerchantMatch is the result of resolving a raw acquirer descriptor
// to a canonical merchant. Returned by MerchantEnricher.Enrich.
type MerchantMatch struct {
	// MerchantID is the canonical merchant identifier (e.g. "mer_aws").
	// Empty when no match crossed the confidence threshold.
	MerchantID string
	// CanonicalName is the human-readable merchant name.
	CanonicalName string
	// Category is the canonical category ("software", "travel", ...).
	Category string
	// PrimaryMCC is the merchant's typical MCC code.
	PrimaryMCC string
	// Country is the merchant's primary country (ISO 3166-1 alpha-2).
	Country string
	// RiskScore is the operator-assigned merchant risk (0-100). Higher
	// is riskier.
	RiskScore int
	// Confidence is the matcher's confidence in this result, 0-1.
	Confidence float64
	// Source is the matching pipeline stage that produced the result:
	// "alias_exact" | "alias_normalized" | "trigram" | "none".
	Source string
}

// MerchantEnricher resolves raw descriptors to canonical merchants.
// The in-house local adapter implements alias-first matching with a
// trigram fallback against the merchants table.
type MerchantEnricher interface {
	Enrich(ctx context.Context, descriptor string) (*MerchantMatch, error)
}

// ErrNoMatch is returned by MerchantEnricher.Enrich when no candidate
// crossed the confidence threshold. Callers should treat this as a
// soft miss (the descriptor is still recorded as-is on the transaction).
var ErrNoMatch = errors.New("enrichment: no merchant match")
