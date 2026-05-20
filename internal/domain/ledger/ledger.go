// Package ledger is Brexit's in-house double-entry ledger.
//
// The ledger is authoritative for all monetary state. Every change to an
// account balance is expressed as a Transaction with two or more balanced
// Entries - one per side, summing to zero per currency.
//
// Two concepts coexist:
//
//   - Posted balance: the net of all posted entries on an account.
//   - Holds: provisional reservations against an account, placed during
//     authorization and cleared into a posted Transaction at capture time.
//
// Available balance is posted minus active-hold sum. Concurrent holds
// against the same account are serialized via SELECT FOR UPDATE on the
// account's row in ledger_account_balances; concurrent operations against
// different accounts proceed in parallel.
//
// This file defines the pure types and balance-math invariants. The
// DB-backed implementation lives in store.go.
package ledger

import (
	"errors"
	"fmt"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// AccountType partitions ledger accounts in the standard accounting sense.
type AccountType string

const (
	AccountAsset     AccountType = "asset"
	AccountLiability AccountType = "liability"
	AccountEquity    AccountType = "equity"
	AccountRevenue   AccountType = "revenue"
	AccountExpense   AccountType = "expense"
)

// NormalSide is the side (debit/credit) on which an account's balance
// normally increases. Asset and expense accounts have a debit normal side;
// liability/equity/revenue have credit.
type NormalSide string

const (
	SideDebit  NormalSide = "debit"
	SideCredit NormalSide = "credit"
)

// NormalSideFor returns the conventional normal side for the given account
// type. Callers may override (e.g. contra-asset accounts) by passing an
// explicit normal_side when creating the account.
func NormalSideFor(t AccountType) NormalSide {
	switch t {
	case AccountAsset, AccountExpense:
		return SideDebit
	case AccountLiability, AccountEquity, AccountRevenue:
		return SideCredit
	default:
		return SideDebit
	}
}

// TransactionType narrates why a transaction was posted.
type TransactionType string

const (
	TxnAuth         TransactionType = "auth"
	TxnCapture      TransactionType = "capture"
	TxnRefund       TransactionType = "refund"
	TxnFee          TransactionType = "fee"
	TxnTransfer     TransactionType = "transfer"
	TxnIntercompany TransactionType = "intercompany"
	TxnAdjustment   TransactionType = "adjustment"
)

// TransactionStatus follows the canonical state machine.
type TransactionStatus string

const (
	TxnStatusPending TransactionStatus = "pending"
	TxnStatusPosted  TransactionStatus = "posted"
	TxnStatusVoided  TransactionStatus = "voided"
)

// HoldStatus tracks the lifecycle of an authorization hold.
type HoldStatus string

const (
	HoldActive  HoldStatus = "active"
	HoldCleared HoldStatus = "cleared"
	HoldExpired HoldStatus = "expired"
	HoldVoided  HoldStatus = "voided"
)

// Account is a single account in the chart of accounts for a legal entity.
type Account struct {
	ID            ids.AccountID
	LegalEntityID ids.LegalEntityID
	Type          AccountType
	NormalSide    NormalSide
	Currency      money.Currency
	Name          string
	ExternalRef   string
	CreditLimit   money.Money // 0 means no credit line; available = posted + this - hold
	ClosedAt      *time.Time
	CreatedAt     time.Time
}

// CreateAccountRequest is the input to Store.CreateAccount.
type CreateAccountRequest struct {
	LegalEntityID ids.LegalEntityID
	Type          AccountType
	NormalSide    NormalSide // optional; defaults from Type
	Currency      money.Currency
	Name          string
	ExternalRef   string // optional; if set, must be unique per entity
	// CreditLimitMinor opts the account into a credit line. Holds may be
	// placed up to (posted + credit_limit). Zero (the default) preserves
	// the original debit-funded semantics. Currency comes from Currency.
	CreditLimitMinor int64
}

// EntryInput is a single side of a balanced transaction.
type EntryInput struct {
	AccountID ids.AccountID
	Side      NormalSide
	Amount    money.Money
}

// Entry is a persisted journal entry.
type Entry struct {
	ID            ids.EntryID
	TransactionID ids.TransactionID
	AccountID     ids.AccountID
	Side          NormalSide
	Amount        money.Money
	CreatedAt     time.Time
}

// Transaction is a posted (or pending) double-entry transaction.
type Transaction struct {
	ID            ids.TransactionID
	LegalEntityID ids.LegalEntityID
	Type          TransactionType
	Status        TransactionStatus
	ExternalRef   string
	Memo          string
	OccurredAt    time.Time
	PostedAt      *time.Time
	VoidedAt      *time.Time
	CreatedAt     time.Time
	Entries       []Entry
}

// PostTransactionRequest is the input to Store.PostTransaction.
type PostTransactionRequest struct {
	LegalEntityID ids.LegalEntityID
	Type          TransactionType
	Entries       []EntryInput
	ExternalRef   string // optional; idempotency key per (entity, ref)
	Memo          string
	OccurredAt    time.Time // zero => time.Now()
}

// Hold is a provisional reservation against an account.
type Hold struct {
	ID           ids.HoldID
	AccountID    ids.AccountID
	Amount       money.Money
	Status       HoldStatus
	ExternalRef  string
	PlacedAt     time.Time
	ClearedAt    *time.Time
	ExpiresAt    *time.Time
	ClearedTxnID *ids.TransactionID
}

// PlaceHoldRequest is the input to Store.PlaceHold.
type PlaceHoldRequest struct {
	AccountID   ids.AccountID
	Amount      money.Money
	ExternalRef string // optional idempotency key per (account, ref)
	ExpiresAt   *time.Time
}

// ClearHoldRequest captures an active hold by posting a paired transaction
// in the same DB tx that releases the reserved amount and writes the
// posted entries. The caller supplies the entries (typically: debit the
// merchant-expense account, credit the funding account) because the
// ledger doesn't know the chart-of-accounts shape for any given product.
type ClearHoldRequest struct {
	HoldID        ids.HoldID
	LegalEntityID ids.LegalEntityID
	Type          TransactionType
	Entries       []EntryInput
	ExternalRef   string
	Memo          string
	OccurredAt    time.Time
}

// Balance is the projection of an account's posted and hold totals.
type Balance struct {
	AccountID   ids.AccountID
	Currency    money.Currency
	Posted      money.Money // posted minor units expressed on the account's normal side
	Hold        money.Money // sum of active holds
	Available   money.Money // Posted + CreditLimit - Hold
	CreditLimit money.Money // configured per-account credit line; zero for debit-funded accounts
}

// ---- Errors ----

var (
	ErrUnbalanced           = errors.New("ledger: entries do not balance")
	ErrCurrencyMismatch     = errors.New("ledger: currency mismatch")
	ErrInsufficientFunds    = errors.New("ledger: insufficient available balance")
	ErrAccountNotFound      = errors.New("ledger: account not found")
	ErrTransactionNotFound  = errors.New("ledger: transaction not found")
	ErrHoldNotFound         = errors.New("ledger: hold not found")
	ErrHoldNotActive        = errors.New("ledger: hold is not active")
	ErrAmountNotPositive    = errors.New("ledger: amount must be strictly positive")
	ErrDuplicateExternalRef = errors.New("ledger: duplicate external_ref")
	ErrAccountClosed        = errors.New("ledger: account is closed")
	ErrTooFewEntries        = errors.New("ledger: transaction requires at least two entries")
)

// ---- Pure invariants ----

// SignedAmount returns the entry's amount in signed minor units relative to
// debit-positive convention: debits are positive, credits are negative. The
// invariant: the sum over a balanced set of entries is zero per currency.
func SignedAmount(side NormalSide, amount money.Money) int64 {
	if side == SideCredit {
		return -amount.Minor()
	}
	return amount.Minor()
}

// ValidateBalanced ensures the entries are well-formed and balance to zero
// per currency. It does not consult any storage; it is the single source of
// truth for the "transactions are double-entry" invariant.
func ValidateBalanced(entries []EntryInput) error {
	if len(entries) < 2 {
		return ErrTooFewEntries
	}
	type key = money.Currency
	sums := map[key]int64{}
	for i, e := range entries {
		if e.Amount.Minor() <= 0 {
			return fmt.Errorf("%w: entry %d has non-positive amount", ErrAmountNotPositive, i)
		}
		if e.Side != SideDebit && e.Side != SideCredit {
			return fmt.Errorf("ledger: entry %d has invalid side %q", i, e.Side)
		}
		sums[e.Amount.Currency()] += SignedAmount(e.Side, e.Amount)
	}
	for c, sum := range sums {
		if sum != 0 {
			return fmt.Errorf("%w: currency=%s residual=%d", ErrUnbalanced, c, sum)
		}
	}
	return nil
}

// AppliedDelta returns the signed change to an account's posted balance for
// a given entry, expressed in the account's *normal-side* convention: if
// the entry is on the normal side, the delta is positive; otherwise it is
// negative. This is what gets accumulated into ledger_account_balances.
//
// Example: an asset account (normal=debit) credited by 1000 has a delta of
// -1000 - its balance decreases. The same account debited by 1000 has a
// delta of +1000.
func AppliedDelta(normal NormalSide, entrySide NormalSide, amountMinor int64) int64 {
	if entrySide == normal {
		return amountMinor
	}
	return -amountMinor
}
