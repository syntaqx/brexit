// Package local is the Postgres-backed simulation of a business bank
// account provider. It satisfies banking.Rails end-to-end so the
// customer product can open accounts, see balances, and originate
// transfers without an external dependency. Settlement is simulated
// synchronously for transfers ≤ $25k (sandbox-equivalent behaviour);
// larger transfers stay 'submitted' and require an admin endpoint to
// settle, mirroring how real ACH cutoff windows behave.
package local

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/banking"
)

type Adapter struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

var _ banking.Rails = (*Adapter)(nil)

func New(db *pgxpool.Pool, clk clock.Clock) *Adapter {
	if clk == nil {
		clk = clock.System{}
	}
	return &Adapter{db: db, clock: clk}
}

func (a *Adapter) OpenAccount(ctx context.Context, req banking.OpenAccountRequest) (*banking.Account, error) {
	if req.LegalEntityID == "" {
		return nil, errors.New("banking/local: legal_entity_id is required")
	}
	if req.Currency == "" {
		req.Currency = money.Currency("USD")
	}
	acc := &banking.Account{
		ID:            ids.NewBankAccountID(),
		ExternalID:    "lcl_acct_" + strings.ToLower(string(ids.NewBankAccountID())),
		LegalEntityID: req.LegalEntityID,
		Status:        banking.AccountStatusOpen,
		RoutingNumber: "021000021", // JPMC test routing
		AccountNumber: randomAccountNumber(),
		Currency:      req.Currency,
		Nickname:      req.Nickname,
		CreatedAt:     a.clock.Now(),
	}
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.bank_accounts (
            id, external_id, legal_entity_id, status,
            routing_number, account_number, currency, nickname, balance_minor, created_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,0,$9)
    `, string(acc.ID), acc.ExternalID, string(acc.LegalEntityID), string(acc.Status),
		acc.RoutingNumber, acc.AccountNumber, string(acc.Currency), acc.Nickname, acc.CreatedAt)
	if err != nil {
		return nil, err
	}
	return acc, nil
}

func (a *Adapter) GetAccount(ctx context.Context, id ids.BankAccountID) (*banking.Account, error) {
	row := a.db.QueryRow(ctx, selectAccount+" WHERE id = $1", string(id))
	return scanAccount(row)
}

func (a *Adapter) ListAccounts(ctx context.Context, entityID ids.LegalEntityID) ([]banking.Account, error) {
	rows, err := a.db.Query(ctx,
		selectAccount+" WHERE legal_entity_id = $1 ORDER BY created_at DESC", string(entityID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []banking.Account{}
	for rows.Next() {
		acc, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *acc)
	}
	return out, rows.Err()
}

func (a *Adapter) InitiateTransfer(ctx context.Context, req banking.InitiateTransferRequest) (*banking.Transfer, error) {
	if req.Direction != "debit" && req.Direction != "credit" {
		return nil, errors.New("banking/local: direction must be debit or credit")
	}
	if req.Amount.Minor() <= 0 {
		return nil, errors.New("banking/local: amount must be > 0")
	}
	t := &banking.Transfer{
		ID:                ids.NewTransferID(),
		ExternalID:        "lcl_tx_" + strings.ToLower(string(ids.NewTransferID())),
		AccountID:         req.AccountID,
		Direction:         req.Direction,
		Amount:            req.Amount,
		Status:            banking.TransferSubmitted,
		CounterpartyName:  req.CounterpartyName,
		CounterpartyRoute: req.CounterpartyRoute,
		CounterpartyAcct:  req.CounterpartyAcct,
		Memo:              req.Memo,
		ExternalRef:       req.ExternalRef,
		CreatedAt:         a.clock.Now(),
	}
	// Auto-settle small transfers - mirrors how sandbox vendors
	// instantly clear test ACH originations.
	if req.Amount.Minor() <= 25_000_00 {
		settled := a.clock.Now()
		t.Status = banking.TransferSettled
		t.SettledAt = &settled
	}
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.bank_transfers (
            id, external_id, account_id, direction, amount_minor, currency, status,
            counterparty_name, counterparty_route, counterparty_acct, memo, external_ref,
            created_at, settled_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
    `, string(t.ID), t.ExternalID, string(t.AccountID), t.Direction,
		t.Amount.Minor(), string(t.Amount.Currency()), string(t.Status),
		t.CounterpartyName, t.CounterpartyRoute, t.CounterpartyAcct,
		t.Memo, t.ExternalRef, t.CreatedAt, t.SettledAt)
	if err != nil {
		return nil, err
	}
	// Adjust the balance for settled credits/debits.
	if t.Status == banking.TransferSettled {
		sign := int64(1)
		if t.Direction == "debit" {
			sign = -1
		}
		if _, err := a.db.Exec(ctx, `
            UPDATE local.bank_accounts SET balance_minor = balance_minor + $1 WHERE id = $2
        `, sign*t.Amount.Minor(), string(t.AccountID)); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (a *Adapter) GetTransfer(ctx context.Context, id ids.TransferID) (*banking.Transfer, error) {
	row := a.db.QueryRow(ctx, selectTransfer+" WHERE id = $1", string(id))
	return scanTransfer(row)
}

func (a *Adapter) ListTransfers(ctx context.Context, accountID ids.BankAccountID, limit int) ([]banking.Transfer, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := a.db.Query(ctx,
		selectTransfer+" WHERE account_id = $1 ORDER BY created_at DESC LIMIT $2",
		string(accountID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []banking.Transfer{}
	for rows.Next() {
		tr, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *tr)
	}
	return out, rows.Err()
}

// ---- scanners ----

const selectAccount = `
    SELECT id, external_id, legal_entity_id, status,
           routing_number, account_number, currency, nickname, created_at
      FROM local.bank_accounts`

const selectTransfer = `
    SELECT id, external_id, account_id, direction, amount_minor, currency, status,
           counterparty_name, counterparty_route, counterparty_acct, memo, external_ref,
           created_at, settled_at
      FROM local.bank_transfers`

type scanner interface {
	Scan(...any) error
}

func scanAccount(s scanner) (*banking.Account, error) {
	var (
		acc      banking.Account
		currency string
		status   string
	)
	err := s.Scan(&acc.ID, &acc.ExternalID, &acc.LegalEntityID, &status,
		&acc.RoutingNumber, &acc.AccountNumber, &currency, &acc.Nickname, &acc.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, banking.ErrNotFound
		}
		return nil, err
	}
	acc.Currency = money.Currency(currency)
	acc.Status = banking.AccountStatus(status)
	return &acc, nil
}

func scanTransfer(s scanner) (*banking.Transfer, error) {
	var (
		t         banking.Transfer
		amount    int64
		currency  string
		status    string
		settledAt *time.Time
	)
	err := s.Scan(&t.ID, &t.ExternalID, &t.AccountID, &t.Direction,
		&amount, &currency, &status,
		&t.CounterpartyName, &t.CounterpartyRoute, &t.CounterpartyAcct,
		&t.Memo, &t.ExternalRef, &t.CreatedAt, &settledAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, banking.ErrNotFound
		}
		return nil, err
	}
	t.Amount = money.New(amount, money.Currency(currency))
	t.Status = banking.TransferStatus(status)
	t.SettledAt = settledAt
	return &t, nil
}

// randomAccountNumber returns a 10-digit sandbox-shape account number.
// Deterministic enough for demos, random enough that two seeds don't
// collide on the unique index.
func randomAccountNumber() string {
	return fmt.Sprintf("8%09d", time.Now().UnixNano()%1_000_000_000)
}
