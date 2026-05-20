// Package local is the Postgres-backed simulation of Plaid. It mints
// short-lived link tokens, accepts a synthetic public_token of the form
// "lcl_public_<institution>" and seeds a plausible linked account with
// fabricated balance + transaction history so underwriting and bill-pay
// flows have something real to read.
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
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
)

type Adapter struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

var _ bank_linking.Linker = (*Adapter)(nil)

func New(db *pgxpool.Pool, clk clock.Clock) *Adapter {
	if clk == nil {
		clk = clock.System{}
	}
	return &Adapter{db: db, clock: clk}
}

func (a *Adapter) CreateLinkToken(ctx context.Context, req bank_linking.CreateLinkTokenRequest) (*bank_linking.LinkToken, error) {
	if req.CustomerID == "" {
		return nil, errors.New("bank_linking/local: customer_id is required")
	}
	now := a.clock.Now()
	token := "lcl_link_" + strings.ToLower(string(ids.NewBankLinkID()))
	exp := now.Add(30 * time.Minute)
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.bank_link_tokens (token, customer_id, legal_entity_id, created_at, expires_at)
        VALUES ($1,$2,$3,$4,$5)
    `, token, string(req.CustomerID), string(req.LegalEntityID), now, exp)
	if err != nil {
		return nil, err
	}
	return &bank_linking.LinkToken{Token: token, ExpiresAt: exp}, nil
}

// ExchangePublicToken accepts a synthetic public_token. In the
// simulation any value is acceptable; the institution is derived from
// the suffix (`lcl_public_chase` → "Chase"). Returns a single seeded
// linked account with two months of transaction history.
func (a *Adapter) ExchangePublicToken(ctx context.Context, req bank_linking.ExchangePublicTokenRequest) ([]bank_linking.LinkedAccount, error) {
	if req.CustomerID == "" {
		return nil, errors.New("bank_linking/local: customer_id is required")
	}
	institution := "First Platypus Bank"
	if strings.HasPrefix(req.PublicToken, "lcl_public_") {
		suffix := strings.TrimPrefix(req.PublicToken, "lcl_public_")
		if suffix != "" {
			institution = strings.Title(suffix) // nolint: staticcheck - fine for demo seed
		}
	}
	now := a.clock.Now()
	id := ids.NewBankLinkID()
	link := bank_linking.LinkedAccount{
		ID:               id,
		ExternalID:       "lcl_acct_" + strings.ToLower(string(id)),
		CustomerID:       req.CustomerID,
		InstitutionName:  institution,
		AccountName:      "Operating Checking",
		AccountType:      "checking",
		Mask:             "0042",
		Currency:         money.Currency("USD"),
		BalanceAvailable: money.New(847_500_00, "USD"),
		BalanceCurrent:   money.New(852_300_00, "USD"),
		LinkedAt:         now,
	}
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.bank_links (
            id, external_id, customer_id, institution_name, account_name,
            account_type, mask, currency, available_minor, current_minor, linked_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
    `, string(link.ID), link.ExternalID, string(link.CustomerID), link.InstitutionName,
		link.AccountName, link.AccountType, link.Mask, string(link.Currency),
		link.BalanceAvailable.Minor(), link.BalanceCurrent.Minor(), link.LinkedAt)
	if err != nil {
		return nil, err
	}
	if err := a.seedTransactions(ctx, link.ID, now); err != nil {
		return nil, err
	}
	return []bank_linking.LinkedAccount{link}, nil
}

func (a *Adapter) seedTransactions(ctx context.Context, linkID ids.BankLinkID, now time.Time) error {
	// Cheap, deterministic-ish seed: 60 days of activity with payroll,
	// SaaS spend, and vendor payments - enough for credit underwriting
	// to compute runway.
	rows := []struct {
		days   int
		amount int64
		desc   string
		mcc    string
		debit  bool
	}{
		{1, 250_000_00, "Stripe Payout", "merchant_inflow", false},
		{3, 18_500_00, "AWS", "software", true},
		{7, 125_000_00, "Payroll - Gusto", "payroll", true},
		{14, 18_500_00, "AWS", "software", true},
		{15, 250_000_00, "Stripe Payout", "merchant_inflow", false},
		{21, 125_000_00, "Payroll - Gusto", "payroll", true},
		{30, 18_500_00, "AWS", "software", true},
		{32, 250_000_00, "Stripe Payout", "merchant_inflow", false},
		{45, 18_500_00, "AWS", "software", true},
		{60, 125_000_00, "Payroll - Gusto", "payroll", true},
	}
	for _, r := range rows {
		amt := r.amount
		if !r.debit {
			amt = -amt
		}
		_, err := a.db.Exec(ctx, `
            INSERT INTO local.bank_link_transactions
            (id, link_id, occurred_at, amount_minor, currency, description, merchant_name, category, pending)
            VALUES ($1,$2,$3,$4,'USD',$5,$5,$6,false)
        `, "lcl_txn_"+randomSuffix(), string(linkID),
			now.Add(-time.Duration(r.days)*24*time.Hour),
			amt, r.desc, r.mcc)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *Adapter) GetLink(ctx context.Context, id ids.BankLinkID) (*bank_linking.LinkedAccount, error) {
	row := a.db.QueryRow(ctx, selectLink+" WHERE id = $1", string(id))
	return scanLink(row)
}

func (a *Adapter) ListLinks(ctx context.Context, customerID ids.CustomerID) ([]bank_linking.LinkedAccount, error) {
	rows, err := a.db.Query(ctx,
		selectLink+" WHERE customer_id = $1 ORDER BY linked_at DESC", string(customerID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bank_linking.LinkedAccount{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

func (a *Adapter) RefreshBalance(ctx context.Context, id ids.BankLinkID) (*bank_linking.LinkedAccount, error) {
	// No-op in the local sim - balance reflects what we already wrote.
	return a.GetLink(ctx, id)
}

func (a *Adapter) ListTransactions(ctx context.Context, req bank_linking.ListTransactionsRequest) ([]bank_linking.Transaction, error) {
	limit := req.Limit
	if limit <= 0 {
		limit = 200
	}
	from := req.From
	to := req.To
	if to.IsZero() {
		to = a.clock.Now()
	}
	rows, err := a.db.Query(ctx, `
        SELECT link_id, occurred_at, amount_minor, currency, description, merchant_name, category, pending
          FROM local.bank_link_transactions
         WHERE link_id = $1
           AND ($2::timestamptz IS NULL OR occurred_at >= $2)
           AND occurred_at <= $3
         ORDER BY occurred_at DESC
         LIMIT $4
    `, string(req.LinkID), nullableTime(from), to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bank_linking.Transaction{}
	for rows.Next() {
		var (
			tx       bank_linking.Transaction
			amount   int64
			currency string
		)
		if err := rows.Scan(&tx.LinkID, &tx.OccurredAt, &amount, &currency,
			&tx.Description, &tx.MerchantName, &tx.Category, &tx.Pending); err != nil {
			return nil, err
		}
		tx.Amount = money.New(amount, money.Currency(currency))
		out = append(out, tx)
	}
	return out, rows.Err()
}

func (a *Adapter) Unlink(ctx context.Context, id ids.BankLinkID) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM local.bank_links WHERE id = $1`, string(id))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return bank_linking.ErrNotFound
	}
	return nil
}

const selectLink = `
    SELECT id, external_id, customer_id, institution_name, account_name,
           account_type, mask, currency, available_minor, current_minor, linked_at
      FROM local.bank_links`

type scanner interface {
	Scan(...any) error
}

func scanLink(s scanner) (*bank_linking.LinkedAccount, error) {
	var (
		l        bank_linking.LinkedAccount
		currency string
		avail    int64
		cur      int64
	)
	err := s.Scan(&l.ID, &l.ExternalID, &l.CustomerID, &l.InstitutionName,
		&l.AccountName, &l.AccountType, &l.Mask, &currency, &avail, &cur, &l.LinkedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, bank_linking.ErrNotFound
		}
		return nil, err
	}
	l.Currency = money.Currency(currency)
	l.BalanceAvailable = money.New(avail, l.Currency)
	l.BalanceCurrent = money.New(cur, l.Currency)
	return &l, nil
}

func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func randomSuffix() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
