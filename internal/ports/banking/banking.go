// Package banking is the capability port for the Brexit business bank
// account. Adapters back the customer-facing checking + savings surfaces
// against either a local simulation (default) or a real BaaS provider
// like Increase. The hot path here is much looser than cards (no
// sub-100ms requirement) - money movement uses async settlement and
// webhooks confirm finality.
package banking

import (
	"context"
	"errors"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// AccountStatus is the lifecycle state of a Brexit business account.
type AccountStatus string

const (
	AccountStatusPending AccountStatus = "pending"
	AccountStatusOpen    AccountStatus = "open"
	AccountStatusClosed  AccountStatus = "closed"
	AccountStatusFrozen  AccountStatus = "frozen"
)

// Account is the adapter-agnostic representation of a Brexit business
// bank account at the underlying provider.
type Account struct {
	ID            ids.BankAccountID
	ExternalID    string // provider-side identifier
	LegalEntityID ids.LegalEntityID
	Status        AccountStatus
	RoutingNumber string
	AccountNumber string // sensitive; fetch on demand only
	Currency      money.Currency
	Nickname      string
	CreatedAt     time.Time
}

// TransferStatus is the lifecycle of an ACH/wire transfer.
type TransferStatus string

const (
	TransferPending   TransferStatus = "pending"
	TransferSubmitted TransferStatus = "submitted"
	TransferSettled   TransferStatus = "settled"
	TransferReturned  TransferStatus = "returned"
	TransferFailed    TransferStatus = "failed"
)

// Transfer is a money movement instruction against an Account.
type Transfer struct {
	ID                ids.TransferID
	ExternalID        string
	AccountID         ids.BankAccountID
	Direction         string // "debit" or "credit"
	Amount            money.Money
	Status            TransferStatus
	CounterpartyName  string
	CounterpartyRoute string
	CounterpartyAcct  string
	Memo              string
	ExternalRef       string
	CreatedAt         time.Time
	SettledAt         *time.Time
}

// OpenAccountRequest is the input to Rails.OpenAccount.
type OpenAccountRequest struct {
	LegalEntityID ids.LegalEntityID
	Currency      money.Currency
	Nickname      string
}

// InitiateTransferRequest is the input to Rails.InitiateTransfer.
type InitiateTransferRequest struct {
	AccountID         ids.BankAccountID
	Direction         string
	Amount            money.Money
	CounterpartyName  string
	CounterpartyRoute string
	CounterpartyAcct  string
	Memo              string
	ExternalRef       string
}

// Rails is the port every banking adapter implements.
type Rails interface {
	OpenAccount(ctx context.Context, req OpenAccountRequest) (*Account, error)
	GetAccount(ctx context.Context, id ids.BankAccountID) (*Account, error)
	ListAccounts(ctx context.Context, entityID ids.LegalEntityID) ([]Account, error)

	InitiateTransfer(ctx context.Context, req InitiateTransferRequest) (*Transfer, error)
	GetTransfer(ctx context.Context, id ids.TransferID) (*Transfer, error)
	ListTransfers(ctx context.Context, accountID ids.BankAccountID, limit int) ([]Transfer, error)
}

// ErrNotFound is returned when an adapter cannot locate the requested
// account or transfer.
var ErrNotFound = errors.New("banking: not found")
