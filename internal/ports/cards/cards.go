// Package cards is the capability port for card issuing. Adapters implement
// this interface against either local simulation (default), vendor sandboxes
// (Lithic), or vendor production environments.
//
// Domain code only ever depends on this package, never on adapters or vendor
// SDKs directly. The AdapterRouter resolves the correct implementation per
// request based on the calling customer and process configuration.
package cards

import (
	"context"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// CardType is the issuance form factor.
type CardType string

const (
	CardTypeVirtual  CardType = "virtual"
	CardTypePhysical CardType = "physical"
)

// CardStatus is the lifecycle state of an issued card.
type CardStatus string

const (
	CardStatusActive     CardStatus = "active"
	CardStatusFrozen     CardStatus = "frozen"
	CardStatusTerminated CardStatus = "terminated"
)

// Card is the adapter-agnostic representation of an issued card. Sensitive
// fields (PAN, CVC) are deliberately excluded; vault them in the adapter
// layer and expose only via secure reveal endpoints when needed.
type Card struct {
	ID               ids.CardID
	ExternalID       string // adapter-side identifier (e.g. Lithic card token)
	CardholderID     ids.UserID
	LegalEntityID    ids.LegalEntityID
	FundingAccountID ids.AccountID // ledger account this card spends against
	Type             CardType
	Status           CardStatus
	Last4            string
	Brand            string // "visa", "mastercard", etc.
	LimitMinor       int64
	LimitCurrency    money.Currency
	Nickname         string
	CreatedAt        time.Time
}

// CreateCardRequest is the input to Issuer.CreateCard.
type CreateCardRequest struct {
	CardholderID     ids.UserID
	LegalEntityID    ids.LegalEntityID
	FundingAccountID ids.AccountID // required; the ledger account the card spends against
	Type             CardType
	Limit            money.Money
	Nickname         string
}

// UpdateCardRequest patches the mutable fields of a card. Pointer fields are
// applied only when non-nil so callers can leave unspecified fields alone.
type UpdateCardRequest struct {
	Status   *CardStatus
	Limit    *money.Money
	Nickname *string
}

// Issuer is the port every card adapter implements.
type Issuer interface {
	// CreateCard issues a new card. Implementations must populate Card.ID
	// (Brexit-side identifier) and Card.ExternalID (adapter-side token).
	CreateCard(ctx context.Context, req CreateCardRequest) (*Card, error)

	// GetCard returns a card by its Brexit-side identifier.
	GetCard(ctx context.Context, id ids.CardID) (*Card, error)

	// GetCardByExternalID returns a card by its adapter-side token (e.g.
	// Lithic card token, local "lcl_card_…" handle). Auth webhooks arrive
	// with only the external token, so the auth_engine resolves cards
	// through this path before reaching the ledger.
	GetCardByExternalID(ctx context.Context, externalID string) (*Card, error)

	// ListCards returns cards belonging to the given legal entity, optionally
	// filtered by status. Pagination is left to higher layers for now.
	ListCards(ctx context.Context, entityID ids.LegalEntityID, status *CardStatus) ([]Card, error)

	// UpdateCard applies the supplied patch.
	UpdateCard(ctx context.Context, id ids.CardID, req UpdateCardRequest) (*Card, error)

	// Terminate permanently retires a card. The card is unusable thereafter.
	Terminate(ctx context.Context, id ids.CardID, reason string) error
}
