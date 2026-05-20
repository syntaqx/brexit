// Package bank_linking is the capability port for linking an external
// bank account (typically the customer's primary operating account) so
// Brexit can pull underwriting data and originate funding transfers.
// The classic vendor is Plaid; local development uses a faithful
// simulation that mints fake link tokens and persists fake institutions
// in the local.* schema.
package bank_linking

import (
	"context"
	"errors"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// LinkToken is the short-lived handle the frontend uses to launch the
// vendor's account-selection UI. The frontend exchanges it for an access
// token; the access token is what subsequently identifies the linked
// account on the backend.
type LinkToken struct {
	Token     string
	ExpiresAt time.Time
}

// LinkedAccount is a real-world external bank account a customer has
// authorized Brexit to read from / pull from.
type LinkedAccount struct {
	ID               ids.BankLinkID
	ExternalID       string
	CustomerID       ids.CustomerID
	InstitutionName  string
	AccountName      string
	AccountType      string // checking, savings, etc.
	Mask             string // last 4 of account number
	Currency         money.Currency
	BalanceAvailable money.Money
	BalanceCurrent   money.Money
	LinkedAt         time.Time
}

// Transaction is one row from the linked account's transaction stream.
// Used by underwriting to build cash-flow features.
type Transaction struct {
	ExternalID   string
	LinkID       ids.BankLinkID
	OccurredAt   time.Time
	Amount       money.Money // sign convention: positive = outflow from customer
	Description  string
	MerchantName string
	Category     string
	Pending      bool
}

// CreateLinkTokenRequest is the input to Linker.CreateLinkToken.
type CreateLinkTokenRequest struct {
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	WebhookURL    string
}

// ExchangePublicTokenRequest is the input to Linker.ExchangePublicToken.
type ExchangePublicTokenRequest struct {
	CustomerID  ids.CustomerID
	PublicToken string
}

// ListTransactionsRequest is the input to Linker.ListTransactions.
type ListTransactionsRequest struct {
	LinkID ids.BankLinkID
	From   time.Time
	To     time.Time
	Limit  int
}

// Linker is the port every bank-linking adapter implements.
type Linker interface {
	CreateLinkToken(ctx context.Context, req CreateLinkTokenRequest) (*LinkToken, error)
	ExchangePublicToken(ctx context.Context, req ExchangePublicTokenRequest) ([]LinkedAccount, error)
	GetLink(ctx context.Context, id ids.BankLinkID) (*LinkedAccount, error)
	ListLinks(ctx context.Context, customerID ids.CustomerID) ([]LinkedAccount, error)
	RefreshBalance(ctx context.Context, id ids.BankLinkID) (*LinkedAccount, error)
	ListTransactions(ctx context.Context, req ListTransactionsRequest) ([]Transaction, error)
	Unlink(ctx context.Context, id ids.BankLinkID) error
}

// ErrNotFound is returned when an adapter cannot locate the requested link.
var ErrNotFound = errors.New("bank_linking: not found")
