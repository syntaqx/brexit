// Package local implements accounting.Sync against a local Postgres
// schema. Syncs are no-ops as far as external systems are concerned,
// but every call writes a durable row to `local.accounting_entries`
// / `local.accounting_vendors` so demos can show "synced to QBO"
// without any vendor credentials.
package local

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/ports/accounting"
)

type Adapter struct {
	db *pgxpool.Pool
}

var _ accounting.Sync = (*Adapter)(nil)

func New(db *pgxpool.Pool) *Adapter { return &Adapter{db: db} }

func (a *Adapter) SyncJournalEntry(ctx context.Context, conn accounting.Connection, entry accounting.JournalEntry) (*accounting.JournalSyncResult, error) {
	if err := validateBalanced(entry); err != nil {
		return nil, err
	}
	externalID := "lcl_je_" + entry.BrexitID
	now := time.Now().UTC()
	linesJSON, err := json.Marshal(entry.Lines)
	if err != nil {
		return nil, err
	}
	_, err = a.db.Exec(ctx, `
        INSERT INTO local.accounting_entries (
            id, customer_id, vendor, realm_id, brexit_id, external_id,
            entry_date, memo, currency, lines, synced_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
        ON CONFLICT (customer_id, vendor, brexit_id) DO UPDATE SET
            external_id = EXCLUDED.external_id,
            synced_at = EXCLUDED.synced_at
    `, externalID, conn.CustomerID, conn.Vendor, conn.RealmID,
		entry.BrexitID, externalID, entry.Date, entry.Memo,
		entry.Currency, linesJSON, now)
	if err != nil {
		return nil, fmt.Errorf("local accounting: insert entry: %w", err)
	}
	return &accounting.JournalSyncResult{ExternalID: externalID, SyncedAt: now}, nil
}

func (a *Adapter) SyncVendor(ctx context.Context, conn accounting.Connection, v accounting.Vendor) (*accounting.VendorSyncResult, error) {
	externalID := "lcl_vnd_" + v.BrexitID
	now := time.Now().UTC()
	addrJSON, _ := json.Marshal(v.Address)
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.accounting_vendors (
            id, customer_id, vendor, realm_id, brexit_id, external_id,
            display_name, email, phone, tax_id, address, primary_account, synced_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
        ON CONFLICT (customer_id, vendor, brexit_id) DO UPDATE SET
            external_id = EXCLUDED.external_id,
            display_name = EXCLUDED.display_name,
            synced_at = EXCLUDED.synced_at
    `, externalID, conn.CustomerID, conn.Vendor, conn.RealmID,
		v.BrexitID, externalID, v.DisplayName, v.Email, v.Phone,
		v.TaxID, addrJSON, v.PrimaryAccount, now)
	if err != nil {
		return nil, fmt.Errorf("local accounting: insert vendor: %w", err)
	}
	return &accounting.VendorSyncResult{ExternalID: externalID, SyncedAt: now}, nil
}

// ListAccounts returns a canned chart of accounts so demos show
// realistic-looking expense / asset / liability options.
func (a *Adapter) ListAccounts(ctx context.Context, conn accounting.Connection) ([]accounting.Account, error) {
	return []accounting.Account{
		{ExternalID: "1000", Name: "Cash", AccountType: "Asset", SubType: "Bank", Currency: "USD", Active: true},
		{ExternalID: "1200", Name: "Accounts Receivable", AccountType: "Asset", Currency: "USD", Active: true},
		{ExternalID: "2000", Name: "Accounts Payable", AccountType: "Liability", Currency: "USD", Active: true},
		{ExternalID: "3000", Name: "Owner's Equity", AccountType: "Equity", Currency: "USD", Active: true},
		{ExternalID: "4000", Name: "Revenue", AccountType: "Revenue", Currency: "USD", Active: true},
		{ExternalID: "6000", Name: "Software & SaaS", AccountType: "Expense", Currency: "USD", Active: true},
		{ExternalID: "6100", Name: "Travel", AccountType: "Expense", Currency: "USD", Active: true},
		{ExternalID: "6200", Name: "Meals & Entertainment", AccountType: "Expense", Currency: "USD", Active: true},
		{ExternalID: "6300", Name: "Office Supplies", AccountType: "Expense", Currency: "USD", Active: true},
	}, nil
}

func (a *Adapter) Ping(ctx context.Context, conn accounting.Connection) error {
	return a.db.QueryRow(ctx, "SELECT 1").Scan(new(int))
}

func validateBalanced(e accounting.JournalEntry) error {
	if len(e.Lines) < 2 {
		return accounting.ErrUnbalanced
	}
	var debits, credits int64
	for _, l := range e.Lines {
		debits += l.DebitMinor
		credits += l.CreditMinor
	}
	if debits != credits {
		return accounting.ErrUnbalanced
	}
	return nil
}
