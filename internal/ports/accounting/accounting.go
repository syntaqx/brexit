// Package accounting is the capability port for syncing Brexit
// transactions and vendors into external general-ledger systems. The
// real adapter targets QuickBooks Online; future work may add Xero,
// NetSuite, Sage. The port is shaped around journal entries and
// vendor (a.k.a. "supplier") records since those cover the bookkeeping
// flow for spend platforms.
//
// Adapters are connection-scoped: one Adapter instance represents one
// linked QBO realm for one customer. The connection details (realm ID,
// access token, refresh token, expiry) live in `accounting_connections`
// in Postgres and are passed to the adapter via NewConnection.
package accounting

import (
	"context"
	"errors"
	"time"
)

// Connection is everything required to talk to one external accounting
// realm on behalf of one customer.
type Connection struct {
	CustomerID   string
	Vendor       string // "qbo", "local", future: "xero", "netsuite"
	RealmID      string
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	Extra        map[string]string
}

// JournalEntry is the shape pushed to the external GL. One entry has
// two or more balanced lines; debits and credits must sum to zero per
// currency before the adapter accepts it.
type JournalEntry struct {
	BrexitID  string
	Date      time.Time
	Memo      string
	Reference string
	Currency  string
	Lines     []JournalLine
}

// JournalLine is one side of a double-entry posting. Exactly one of
// DebitMinor / CreditMinor must be non-zero.
type JournalLine struct {
	AccountExternalID string // ID in the external system
	AccountName       string // human-readable hint; the adapter resolves to external ID when AccountExternalID is empty
	Description       string
	DebitMinor        int64
	CreditMinor       int64
	Class             string // optional dimension (department, project, etc.)
}

// JournalSyncResult is the receipt for a SyncJournalEntry call.
type JournalSyncResult struct {
	ExternalID string
	SyncedAt   time.Time
}

// Vendor is a payee/supplier in the external GL.
type Vendor struct {
	BrexitID       string
	DisplayName    string
	Email          string
	Phone          string
	TaxID          string
	Address        Address
	PrimaryAccount string // suggested expense account
}

// Address is a US-style billing/remit-to address.
type Address struct {
	Line1, Line2, City, Region, PostalCode, Country string
}

// VendorSyncResult is the receipt for a SyncVendor call.
type VendorSyncResult struct {
	ExternalID string
	SyncedAt   time.Time
}

// Sync is the connection-bound port every accounting adapter implements.
type Sync interface {
	SyncJournalEntry(ctx context.Context, conn Connection, entry JournalEntry) (*JournalSyncResult, error)
	SyncVendor(ctx context.Context, conn Connection, vendor Vendor) (*VendorSyncResult, error)
	ListAccounts(ctx context.Context, conn Connection) ([]Account, error)
	Ping(ctx context.Context, conn Connection) error
}

// Account is a chart-of-accounts row from the external GL.
type Account struct {
	ExternalID  string
	Name        string
	AccountType string // "Expense", "Asset", "Liability", "Equity", "Revenue"
	SubType     string
	Currency    string
	Active      bool
}

// ErrUnbalanced is returned when a JournalEntry's debits and credits
// don't sum to zero per currency.
var ErrUnbalanced = errors.New("accounting: journal entry is unbalanced")

// ErrConnectionInvalid is returned when the access token has expired
// and refresh failed.
var ErrConnectionInvalid = errors.New("accounting: connection invalid; reauth required")
