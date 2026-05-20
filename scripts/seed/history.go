// history.go fills out every demo customer with enough operational state
// that the customer dashboard, transactions list, approvals queue, and
// the Sudo operator console all have real rows to render - not just
// zeros and "no recent activity". It runs after upsertDemoTenant +
// seedExtraTenants so every customer in the DB gets the same treatment.
//
// Everything is idempotent: external_ref keys on the ledger side, fixed
// IDs on the application side, ON CONFLICT clauses everywhere else.
// Re-running `make seed` adds nothing the second time.

package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	cardsadapters "github.com/syntaqx/brexit/internal/adapters/cards"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// tenantRef points at one row from each of customers/legal_entities/users
// that the history-seeder needs to drive everything else for a customer.
type tenantRef struct {
	customerID ids.CustomerID
	entityID   ids.LegalEntityID
	userID     ids.UserID
	customer   string // legal name, for log lines and notification copy
}

// seedRichHistoryForAll walks every customer in the DB and ensures
// each has a primary entity + primary user + funding + cards + history.
// Customers without a primary entity or any users are skipped (the
// other seed steps shouldn't ever produce that shape, but we don't
// want to crash if they do).
func seedRichHistoryForAll(ctx context.Context, pool *pgxpool.Pool, store *ledger.Store, log *slog.Logger) error {
	tenants, err := loadTenantRefs(ctx, pool)
	if err != nil {
		return fmt.Errorf("load tenants: %w", err)
	}
	cardsReg := cardsadapters.New(cardsadapters.Deps{DB: pool, Clock: clock.System{}})
	issuer := cardsReg.Must(cardsadapters.AdapterLocal)

	for _, t := range tenants {
		funding, existed, err := ensureFundingAccount(ctx, pool, store, t.entityID)
		if err != nil {
			return fmt.Errorf("funding for %s: %w", t.customer, err)
		}
		// Only the very first time we see this entity: post the
		// opening equity deposit so the funding account has cash.
		if !existed && !accountHasEntries(ctx, pool, funding) {
			if err := openingDeposit(ctx, store, t.entityID, funding, money.InUSD(5_000_000)); err != nil {
				return fmt.Errorf("opening deposit for %s: %w", t.customer, err)
			}
		}
		if err := ensureCards(ctx, pool, issuer, t, funding, log); err != nil {
			return fmt.Errorf("cards for %s: %w", t.customer, err)
		}
		if err := seedHistory(ctx, pool, store, t, funding, log); err != nil {
			return fmt.Errorf("history for %s: %w", t.customer, err)
		}
	}
	return nil
}

func loadTenantRefs(ctx context.Context, pool *pgxpool.Pool) ([]tenantRef, error) {
	rows, err := pool.Query(ctx, `
		SELECT c.id, c.legal_name,
		       (SELECT id FROM legal_entities WHERE customer_id = c.id AND is_primary = true LIMIT 1) AS entity_id,
		       (SELECT u.id FROM memberships m
		          JOIN users u ON u.id = m.user_id
		         WHERE m.customer_id = c.id AND m.customer_role IN ('owner','admin')
		         ORDER BY (m.customer_role = 'owner') DESC, m.created_at
		         LIMIT 1) AS user_id
		  FROM customers c
		 ORDER BY c.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tenantRef{}
	for rows.Next() {
		var (
			cid, name        string
			entityID, userID *string
		)
		if err := rows.Scan(&cid, &name, &entityID, &userID); err != nil {
			return nil, err
		}
		if entityID == nil || userID == nil {
			continue
		}
		out = append(out, tenantRef{
			customerID: ids.CustomerID(cid),
			entityID:   ids.LegalEntityID(*entityID),
			userID:     ids.UserID(*userID),
			customer:   name,
		})
	}
	return out, rows.Err()
}

func accountHasEntries(ctx context.Context, pool *pgxpool.Pool, acc ids.AccountID) bool {
	var n int
	_ = pool.QueryRow(ctx,
		`SELECT count(*) FROM ledger_entries WHERE account_id = $1 LIMIT 1`,
		string(acc),
	).Scan(&n)
	return n > 0
}

// ensureCards issues a small starter set of cards for the entity if it
// has none. The default mix is 1 physical + 2 virtual, all funded from
// the shared operating account - realistic for a small business.
func ensureCards(ctx context.Context, pool *pgxpool.Pool, issuer cards.Issuer, t tenantRef, funding ids.AccountID, log *slog.Logger) error {
	existing, err := issuer.ListCards(ctx, t.entityID, nil)
	if err != nil {
		return err
	}
	if len(existing) >= 3 {
		return nil
	}
	reqs := []cards.CreateCardRequest{
		{CardholderID: t.userID, LegalEntityID: t.entityID, FundingAccountID: funding, Type: cards.CardTypeVirtual, Limit: money.InUSD(100_000), Nickname: "Software & Subscriptions"},
		{CardholderID: t.userID, LegalEntityID: t.entityID, FundingAccountID: funding, Type: cards.CardTypeVirtual, Limit: money.InUSD(50_000), Nickname: "Travel"},
		{CardholderID: t.userID, LegalEntityID: t.entityID, FundingAccountID: funding, Type: cards.CardTypePhysical, Limit: money.InUSD(250_000), Nickname: "Office"},
	}
	for _, req := range reqs {
		c, err := issuer.CreateCard(ctx, req)
		if err != nil {
			return err
		}
		log.Info("issued card",
			"customer", t.customer, "id", c.ID, "type", c.Type,
			"limit", money.New(c.LimitMinor, c.LimitCurrency).String(),
			"last4", c.Last4, "nickname", c.Nickname,
		)
	}
	return nil
}

// merchantSample is the static set we pick from when generating fake
// card activity. Kept small and well-known so the dashboard looks like
// a real business's spend without needing to query the merchants table.
type merchantSample struct {
	Name     string
	MCC      string
	Category string
	// Amount range in minor units (cents).
	MinMinor int64
	MaxMinor int64
}

var seedMerchants = []merchantSample{
	{"GitHub", "7372", "software", 2_900, 39_900},
	{"Vercel", "7372", "software", 2_000, 250_00},
	{"Cloudflare", "7372", "software", 500, 200_00},
	{"Datadog", "7372", "software", 99_00, 1_500_00},
	{"Notion", "7372", "software", 10_00, 80_00},
	{"OpenAI", "7372", "software", 20_00, 800_00},
	{"Linear", "7372", "software", 8_00, 80_00},
	{"AWS", "7372", "software", 500_00, 8_000_00},
	{"Zoom", "4814", "software", 14_99, 200_00},
	{"Slack", "7372", "software", 7_25, 600_00},
	{"Figma", "7372", "software", 12_00, 180_00},
	{"Delta Air Lines", "4511", "travel", 200_00, 1_400_00},
	{"United Airlines", "4511", "travel", 180_00, 1_200_00},
	{"Marriott", "7011", "travel", 180_00, 700_00},
	{"Airbnb", "7011", "travel", 90_00, 600_00},
	{"Uber", "4121", "transportation", 12_00, 90_00},
	{"Lyft", "4121", "transportation", 10_00, 80_00},
	{"Starbucks", "5814", "food", 4_25, 28_50},
	{"Sweetgreen", "5812", "food", 14_50, 42_00},
	{"Chipotle", "5812", "food", 11_00, 28_00},
	{"Whole Foods", "5411", "food", 12_00, 220_00},
	{"FedEx", "4215", "shipping", 6_50, 145_00},
	{"Verizon", "4814", "telecom", 75_00, 320_00},
	{"WeWork", "6513", "office", 290_00, 1_600_00},
}

// seedHistory inserts a wide cross-section of operational state for
// one customer/entity. Idempotency comes from external_ref on the
// ledger side and deterministic IDs (sha1 of (entity, kind, n)) on the
// application side.
//
// What it creates:
//   - card_expense and card_payable accounts (book-keeping)
//   - ~28 posted card auths spread over the last 30 days
//   - 1-3 active holds (current authorizations not yet captured)
//   - 8 expenses (mix of statuses, some linked to transactions)
//   - 5 bills (mix of statuses)
//   - 3 pending approval_requests
//   - 5 notifications in the primary user's inbox
//   - 2 open cases (with seed events)
//   - 2 contacts + 1 company_records row
func seedHistory(ctx context.Context, pool *pgxpool.Pool, store *ledger.Store, t tenantRef, funding ids.AccountID, log *slog.Logger) error {
	expense, err := store.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: t.entityID,
		Type:          ledger.AccountExpense,
		Currency:      money.USD,
		Name:          "Card Spend",
		ExternalRef:   "seed:card-expense",
	})
	if err != nil && !errors.Is(err, ledger.ErrDuplicateExternalRef) {
		return err
	}
	if expense == nil {
		// duplicate: look up
		expense = &ledger.Account{}
		err = pool.QueryRow(ctx,
			`SELECT id FROM ledger_accounts WHERE legal_entity_id = $1 AND external_ref = 'seed:card-expense'`,
			string(t.entityID),
		).Scan(&expense.ID)
		if err != nil {
			return err
		}
	}

	cardIDs, err := loadCardIDs(ctx, pool, t.entityID)
	if err != nil {
		return err
	}
	if len(cardIDs) == 0 {
		return nil
	}

	r := rand.New(rand.NewPCG(deterministicSeed(t.entityID, "history"), 0))
	now := time.Now().UTC()

	// 28 posted transactions across last 30 days.
	for i := 0; i < 28; i++ {
		m := seedMerchants[r.IntN(len(seedMerchants))]
		amt := m.MinMinor + r.Int64N(m.MaxMinor-m.MinMinor+1)
		when := now.Add(-time.Duration(r.IntN(30*24)) * time.Hour).Add(-time.Duration(r.IntN(60)) * time.Minute)
		cardID := cardIDs[r.IntN(len(cardIDs))]
		ref := fmt.Sprintf("seed:auth:%s:%d", t.entityID, i)

		_, perr := store.PostTransaction(ctx, ledger.PostTransactionRequest{
			LegalEntityID: t.entityID,
			Type:          ledger.TxnAdjustment,
			Memo:          m.Name,
			ExternalRef:   ref,
			Entries: []ledger.EntryInput{
				{AccountID: expense.ID, Side: ledger.SideDebit, Amount: money.InUSD(amt)},
				{AccountID: funding, Side: ledger.SideCredit, Amount: money.InUSD(amt)},
			},
		})
		if perr != nil && !errors.Is(perr, ledger.ErrDuplicateExternalRef) {
			return perr
		}

		// Mirror as auth_decisions so the Sudo fraud queue has rows.
		_, err := pool.Exec(ctx, `
			INSERT INTO auth_decisions (
				decided_at, card_id, card_external_id, cardholder_id,
				legal_entity_id, customer_id, amount_minor, currency,
				merchant_name, merchant_mcc, merchant_country,
				decision, fraud_score, external_ref
			) VALUES ($1,$2,$2,$3,$4,$5,$6,'USD',$7,$8,'US','approve',$9,$10)
			ON CONFLICT DO NOTHING
		`, when, cardID, string(t.userID), string(t.entityID), string(t.customerID),
			amt, m.Name, m.MCC, r.IntN(30), ref)
		if err != nil {
			return err
		}
	}

	// A couple of declines so the operator fraud queue has triage work.
	for i := 0; i < 2; i++ {
		m := seedMerchants[r.IntN(len(seedMerchants))]
		amt := m.MaxMinor + 100_00 + r.Int64N(500_00) // > limit-ish
		when := now.Add(-time.Duration(r.IntN(7*24)) * time.Hour)
		cardID := cardIDs[r.IntN(len(cardIDs))]
		ref := fmt.Sprintf("seed:decl:%s:%d", t.entityID, i)
		_, err := pool.Exec(ctx, `
			INSERT INTO auth_decisions (
				decided_at, card_id, card_external_id, cardholder_id,
				legal_entity_id, customer_id, amount_minor, currency,
				merchant_name, merchant_mcc, merchant_country,
				decision, decline_reason, fraud_score, external_ref
			) VALUES ($1,$2,$2,$3,$4,$5,$6,'USD',$7,$8,'US','decline','velocity_limit',$9,$10)
			ON CONFLICT DO NOTHING
		`, when, cardID, string(t.userID), string(t.entityID), string(t.customerID),
			amt, m.Name, m.MCC, 75+r.IntN(20), ref)
		if err != nil {
			return err
		}
	}

	// One or two active holds (not yet captured).
	for i := 0; i < 1+r.IntN(2); i++ {
		m := seedMerchants[r.IntN(len(seedMerchants))]
		amt := m.MinMinor + r.Int64N(m.MaxMinor-m.MinMinor+1)
		ref := fmt.Sprintf("seed:hold:%s:%d", t.entityID, i)
		_ = m // hold memo lives in the caller's domain, ledger doesn't store one
		_, herr := store.PlaceHold(ctx, ledger.PlaceHoldRequest{
			AccountID:   funding,
			Amount:      money.InUSD(amt),
			ExternalRef: ref,
		})
		if herr != nil && !errors.Is(herr, ledger.ErrDuplicateExternalRef) {
			return herr
		}
	}

	// Expenses (8: mix of statuses, some linked to a recent transaction).
	expenseStatuses := []string{"submitted", "needs_receipt", "approved", "reimbursed", "approved", "submitted", "needs_receipt", "approved"}
	for i, status := range expenseStatuses {
		m := seedMerchants[r.IntN(len(seedMerchants))]
		amt := m.MinMinor + r.Int64N(m.MaxMinor-m.MinMinor+1)
		when := now.Add(-time.Duration(r.IntN(20*24)) * time.Hour)
		id := stableID("exp", t.entityID, i)
		_, err := pool.Exec(ctx, `
			INSERT INTO expenses (
				id, customer_id, legal_entity_id, submitted_by,
				amount_minor, currency, merchant_name, merchant_mcc,
				occurred_at, description, category, status
			) VALUES ($1,$2,$3,$4,$5,'USD',$6,$7,$8,$9,$10,$11)
			ON CONFLICT (id) DO NOTHING
		`, id, string(t.customerID), string(t.entityID), string(t.userID),
			amt, m.Name, m.MCC, when, m.Name+" - "+m.Category, m.Category, status)
		if err != nil {
			return err
		}
	}

	// Bills (5: mix of statuses).
	billStatuses := []string{"pending_approval", "scheduled", "paid", "draft", "scheduled"}
	billVendors := []string{"WeWork", "AWS", "Verizon", "Stripe", "Datadog"}
	for i, status := range billStatuses {
		amt := int64(50_000 + r.Int64N(450_000)) // $500 - $5000
		issued := now.Add(-time.Duration(15+r.IntN(20)) * 24 * time.Hour)
		due := issued.Add(time.Duration(15+r.IntN(15)) * 24 * time.Hour)
		var scheduled, paid *time.Time
		if status == "scheduled" || status == "paid" {
			t := issued.Add(time.Duration(10) * 24 * time.Hour)
			scheduled = &t
		}
		if status == "paid" {
			t := *scheduled
			paid = &t
		}
		id := stableID("bill", t.entityID, i)
		_, err := pool.Exec(ctx, `
			INSERT INTO bills (
				id, customer_id, legal_entity_id, vendor_id, invoice_number,
				amount_minor, currency, issued_at, due_at, description,
				status, scheduled_pay_at, paid_at, payment_method
			) VALUES ($1,$2,$3,$4,$5,$6,'USD',$7,$8,$9,$10,$11,$12,'ach')
			ON CONFLICT (id) DO NOTHING
		`, id, string(t.customerID), string(t.entityID),
			"vnd_seed_"+strings.ToLower(billVendors[i]),
			fmt.Sprintf("INV-%04d", 2026000+i+int(r.IntN(900))),
			amt, issued, due,
			billVendors[i]+" monthly invoice",
			status, scheduled, paid)
		if err != nil {
			return err
		}
	}

	// Pending approvals (3).
	for i := 0; i < 3; i++ {
		m := seedMerchants[r.IntN(len(seedMerchants))]
		amt := int64(500_00 + r.Int64N(2_000_00))
		id := stableID("apr", t.entityID, i)
		_, err := pool.Exec(ctx, `
			INSERT INTO approval_requests (
				id, customer_id, legal_entity_id, kind, subject_id,
				requested_by, amount_minor, currency, note, status
			) VALUES ($1,$2,$3,'spend',$4,$5,$6,'USD',$7,'pending')
			ON CONFLICT (id) DO NOTHING
		`, id, string(t.customerID), string(t.entityID),
			stableID("txn-pending", t.entityID, i),
			string(t.userID), amt,
			fmt.Sprintf("Approve %s charge - over per-txn threshold", m.Name))
		if err != nil {
			return err
		}
	}

	// Notifications (5 in the primary user's inbox).
	notifs := []struct {
		category, severity, subject, body string
	}{
		{"approval", "warning", "Approval needed", "A team purchase needs your sign-off."},
		{"card", "info", "New virtual card issued", "Your Travel card is active."},
		{"fraud", "danger", "Declined: velocity limit", "Last attempt blocked at the merchant - we're holding the funds."},
		{"expense", "info", "Receipt missing", "Add a receipt to one of last week's expenses."},
		{"bill", "success", "Bill paid", "ACH transfer to WeWork completed."},
	}
	for i, n := range notifs {
		_, err := pool.Exec(ctx, `
			INSERT INTO notification_inbox (
				user_id, customer_id, category, severity, subject, body, created_at
			)
			SELECT $1, $2, $3, $4, $5, $6, $7
			WHERE NOT EXISTS (
				SELECT 1 FROM notification_inbox
				 WHERE user_id = $1 AND subject = $5 AND category = $3
			)
		`, string(t.userID), string(t.customerID), n.category, n.severity,
			n.subject, n.body, now.Add(-time.Duration(i*7)*time.Hour))
		if err != nil {
			return err
		}
	}

	// Cases (2 open).
	caseSeeds := []struct {
		subject, body, category, priority string
	}{
		{"Charge from Delta showing twice", "Member reports duplicate auth on Apr 14. Please investigate.", "disputes", "high"},
		{"Add cardholder for new hire", "Need a virtual card for our new contractor by Friday.", "general", "normal"},
	}
	for i, c := range caseSeeds {
		id := stableID("case", t.customerID, i)
		_, err := pool.Exec(ctx, `
			INSERT INTO cases (
				id, customer_id, subject, status, priority, category, created_at
			) VALUES ($1, $2, $3, 'open', $4, $5, $6)
			ON CONFLICT (id) DO NOTHING
		`, id, string(t.customerID), c.subject, c.priority, c.category,
			now.Add(-time.Duration(i*36)*time.Hour))
		if err != nil {
			return err
		}
		_, err = pool.Exec(ctx, `
			INSERT INTO case_events (case_id, actor_type, event_type, body)
			SELECT $1, 'user', 'opened', $2
			WHERE NOT EXISTS (SELECT 1 FROM case_events WHERE case_id = $1 AND event_type = 'opened')
		`, id, c.body)
		if err != nil {
			return err
		}
	}

	// CRM substrate: company_records + 2 contacts.
	_, err = pool.Exec(ctx, `
		INSERT INTO company_records (customer_id, lifecycle_stage, health_score, churn_risk_factors)
		VALUES ($1, COALESCE((SELECT lifecycle_stage FROM customers WHERE id = $1), 'active'), $2, ARRAY[]::text[])
		ON CONFLICT (customer_id) DO NOTHING
	`, string(t.customerID), 60+r.IntN(40))
	if err != nil {
		return err
	}
	contactRows := []struct {
		first, last, title string
	}{
		{"Jordan", "Bell", "Head of Finance"},
		{"Casey", "Yu", "Controller"},
	}
	for i, c := range contactRows {
		id := stableID("ctc", t.customerID, i)
		_, err := pool.Exec(ctx, `
			INSERT INTO contacts (id, customer_id, email, first_name, last_name, title, is_primary)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (id) DO NOTHING
		`, id, string(t.customerID),
			strings.ToLower(c.first+"."+c.last+"@"+strings.ReplaceAll(strings.ToLower(t.customer), " ", "")+".example"),
			c.first, c.last, c.title, i == 0)
		if err != nil {
			return err
		}
	}

	log.Info("seeded history",
		"customer", t.customer,
		"cards", len(cardIDs),
		"transactions", 28,
		"expenses", len(expenseStatuses),
		"bills", len(billStatuses),
		"approvals", 3,
		"notifications", len(notifs),
		"cases", len(caseSeeds),
	)
	return nil
}

func loadCardIDs(ctx context.Context, pool *pgxpool.Pool, entity ids.LegalEntityID) ([]ids.CardID, error) {
	rows, err := pool.Query(ctx,
		`SELECT id FROM local.cards WHERE legal_entity_id = $1 ORDER BY created_at`,
		string(entity))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ids.CardID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, ids.CardID(id))
	}
	return out, rows.Err()
}

// deterministicSeed returns a stable u64 seed derived from entity + tag,
// so re-running the seed produces the same history (and ON CONFLICT
// short-circuits the inserts).
func deterministicSeed[T ~string](entity T, tag string) uint64 {
	sum := sha1.Sum([]byte(string(entity) + ":" + tag))
	var u uint64
	for i := 0; i < 8; i++ {
		u = (u << 8) | uint64(sum[i])
	}
	return u
}

// stableID returns a short deterministic ID with the given prefix, so
// every seed run targets the same row and ON CONFLICT short-circuits.
func stableID[T ~string](prefix string, scope T, n int) string {
	sum := sha1.Sum(fmt.Appendf(nil, "%s:%s:%d", prefix, scope, n))
	return prefix + "_" + hex.EncodeToString(sum[:12])
}

// ensure these stay referenced by main.go (defined here so they can be
// shared between the Acme inline path and the rich-history path).
var _ = pgx.ErrNoRows
