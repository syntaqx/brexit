package ledger_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"pgregory.net/rapid"

	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/migrations"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/db"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/migrate"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// dbStore opens a Store against $DATABASE_URL, runs migrations once per
// process, and creates a throwaway customer + legal entity per test so
// runs don't collide. Skips if $DATABASE_URL isn't set or the test is run
// with -short.
func dbStore(t *testing.T) (*ledger.Store, ids.LegalEntityID, *pgxpool.Pool) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping DB tests in -short mode")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping DB-backed ledger tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(pool.Close)

	if _, err := migrate.Apply(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("migrate.Apply: %v", err)
	}

	customerID := ids.NewCustomerID()
	entityID := ids.NewLegalEntityID()
	if _, err := pool.Exec(ctx, `
        INSERT INTO customers (id, legal_name, primary_domain, lifecycle_stage)
        VALUES ($1, $2, $3, 'active')
    `, string(customerID), "ledger-test "+string(customerID), string(customerID)+".test"); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	if _, err := pool.Exec(ctx, `
        INSERT INTO legal_entities (id, customer_id, legal_name, entity_type, country, is_primary, status)
        VALUES ($1, $2, $3, 'corp', 'US', true, 'active')
    `, string(entityID), string(customerID), "ledger-test entity"); err != nil {
		t.Fatalf("insert legal_entity: %v", err)
	}

	return ledger.NewStore(pool, clock.System{}), entityID, pool
}

// fund creates an asset account and posts an opening balance into it from a
// matching equity account; returns the asset account ID for use by tests.
func fund(t *testing.T, s *ledger.Store, entity ids.LegalEntityID, amount money.Money) ids.AccountID {
	t.Helper()
	ctx := context.Background()
	cash, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountAsset,
		Currency: amount.Currency(), Name: "cash",
	})
	if err != nil {
		t.Fatalf("create cash: %v", err)
	}
	equity, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountEquity,
		Currency: amount.Currency(), Name: "equity",
	})
	if err != nil {
		t.Fatalf("create equity: %v", err)
	}
	if _, err := s.PostTransaction(ctx, ledger.PostTransactionRequest{
		LegalEntityID: entity, Type: ledger.TxnAdjustment,
		Entries: []ledger.EntryInput{
			{AccountID: cash.ID, Side: ledger.SideDebit, Amount: amount},
			{AccountID: equity.ID, Side: ledger.SideCredit, Amount: amount},
		},
	}); err != nil {
		t.Fatalf("seed funding txn: %v", err)
	}
	return cash.ID
}

// Basic posted-balance projection: a single transaction must move balance
// by exactly the expected signed delta on both sides.
func TestStore_PostTransaction_UpdatesBalances(t *testing.T) {
	s, entity, _ := dbStore(t)
	cash := fund(t, s, entity, money.InUSD(10_000))
	bal, err := s.GetBalance(context.Background(), cash)
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}
	if bal.Posted.Minor() != 10_000 {
		t.Fatalf("expected posted=10000, got %d", bal.Posted.Minor())
	}
	if !bal.Hold.IsZero() {
		t.Fatalf("expected hold=0, got %d", bal.Hold.Minor())
	}
	if bal.Available.Minor() != 10_000 {
		t.Fatalf("expected available=10000, got %d", bal.Available.Minor())
	}
}

// Holds reduce available without touching posted, and voiding restores it.
func TestStore_HoldLifecycle(t *testing.T) {
	s, entity, _ := dbStore(t)
	ctx := context.Background()
	cash := fund(t, s, entity, money.InUSD(10_000))

	h, err := s.PlaceHold(ctx, ledger.PlaceHoldRequest{
		AccountID: cash, Amount: money.InUSD(3_000),
	})
	if err != nil {
		t.Fatalf("PlaceHold: %v", err)
	}
	b, _ := s.GetBalance(ctx, cash)
	if b.Posted.Minor() != 10_000 || b.Hold.Minor() != 3_000 || b.Available.Minor() != 7_000 {
		t.Fatalf("after hold: %+v", b)
	}

	if err := s.VoidHold(ctx, h.ID); err != nil {
		t.Fatalf("VoidHold: %v", err)
	}
	b, _ = s.GetBalance(ctx, cash)
	if b.Posted.Minor() != 10_000 || b.Hold.Minor() != 0 || b.Available.Minor() != 10_000 {
		t.Fatalf("after void: %+v", b)
	}

	// Voiding the same hold twice is a no-op error.
	if err := s.VoidHold(ctx, h.ID); err == nil {
		t.Fatalf("expected error voiding cleared hold")
	}
}

// PlaceHold beyond available balance is rejected.
func TestStore_PlaceHold_InsufficientFunds(t *testing.T) {
	s, entity, _ := dbStore(t)
	cash := fund(t, s, entity, money.InUSD(1_000))
	if _, err := s.PlaceHold(context.Background(), ledger.PlaceHoldRequest{
		AccountID: cash, Amount: money.InUSD(2_000),
	}); err == nil {
		t.Fatalf("expected ErrInsufficientFunds")
	}
}

// PostTransaction rejects unbalanced input before any disk write - verified
// by checking that balances are unchanged after a failed post.
func TestStore_PostTransaction_RejectsUnbalanced(t *testing.T) {
	s, entity, _ := dbStore(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountAsset, Currency: money.USD, Name: "a",
	})
	if err != nil {
		t.Fatalf("create a: %v", err)
	}
	b, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountAsset, Currency: money.USD, Name: "b",
	})
	if err != nil {
		t.Fatalf("create b: %v", err)
	}
	if _, err := s.PostTransaction(ctx, ledger.PostTransactionRequest{
		LegalEntityID: entity, Type: ledger.TxnTransfer,
		Entries: []ledger.EntryInput{
			{AccountID: a.ID, Side: ledger.SideDebit, Amount: money.InUSD(100)},
			{AccountID: b.ID, Side: ledger.SideCredit, Amount: money.InUSD(99)},
		},
	}); err == nil {
		t.Fatalf("expected unbalanced rejection")
	}
	for _, id := range []ids.AccountID{a.ID, b.ID} {
		bal, _ := s.GetBalance(ctx, id)
		if !bal.Posted.IsZero() {
			t.Fatalf("account %s changed despite rejected txn: %+v", id, bal)
		}
	}
}

// Concurrent holds against the same account must not overspend: when N
// goroutines each try to place a hold for amount A against an account with
// balance B, the number of successes must be floor(B/A) and the post-test
// invariant (posted - hold == available >= 0) must hold.
func TestStore_PlaceHold_ConcurrentSerialization(t *testing.T) {
	s, entity, _ := dbStore(t)
	ctx := context.Background()
	cash := fund(t, s, entity, money.InUSD(5_000))

	const (
		holdAmount = 1_000
		workers    = 8
	)
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.PlaceHold(ctx, ledger.PlaceHoldRequest{
				AccountID: cash, Amount: money.InUSD(holdAmount),
			}); err == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if succeeded != 5 {
		t.Fatalf("expected exactly 5 successful holds (floor(5000/1000)), got %d", succeeded)
	}
	bal, _ := s.GetBalance(ctx, cash)
	if bal.Available.Minor() < 0 {
		t.Fatalf("oversubscribed: available=%d", bal.Available.Minor())
	}
	if bal.Hold.Minor() != int64(succeeded*holdAmount) {
		t.Fatalf("hold sum mismatch: holds=%d expected=%d", bal.Hold.Minor(), succeeded*holdAmount)
	}
}

// Rapid: a sequence of balanced PostTransactions across N accounts must
// leave the system-wide signed sum (posted across all touched accounts on
// their normal side, expressed in debit-positive convention) at zero per
// currency, exactly equal to the sum of all entries.
func TestStore_Prop_SystemSumZero(t *testing.T) {
	s, entity, pool := dbStore(t)
	ctx := context.Background()

	// Create a small chart of accounts: a few assets + a few liabilities,
	// all in USD, to keep the search space tractable.
	const N = 4
	accts := make([]ids.AccountID, 0, N*2)
	for i := 0; i < N; i++ {
		a, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
			LegalEntityID: entity, Type: ledger.AccountAsset,
			Currency: money.USD, Name: "asset",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		l, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
			LegalEntityID: entity, Type: ledger.AccountLiability,
			Currency: money.USD, Name: "liab",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		accts = append(accts, a.ID, l.ID)
	}

	rapid.Check(t, func(t *rapid.T) {
		nTxns := rapid.IntRange(1, 6).Draw(t, "n_txns")
		for k := 0; k < nTxns; k++ {
			i := rapid.IntRange(0, len(accts)-1).Draw(t, "i")
			j := rapid.IntRange(0, len(accts)-1).Draw(t, "j")
			if j == i {
				j = (i + 1) % len(accts)
			}
			amt := rapid.Int64Range(1, 10_000).Draw(t, "amt")
			if _, err := s.PostTransaction(ctx, ledger.PostTransactionRequest{
				LegalEntityID: entity, Type: ledger.TxnTransfer,
				Entries: []ledger.EntryInput{
					{AccountID: accts[i], Side: ledger.SideDebit, Amount: money.InUSD(amt)},
					{AccountID: accts[j], Side: ledger.SideCredit, Amount: money.InUSD(amt)},
				},
			}); err != nil {
				t.Fatalf("PostTransaction: %v", err)
			}
		}

		// Invariant 1: per-transaction entries sum to zero (debit-positive).
		var sumPerTxn int64
		if err := pool.QueryRow(ctx, `
            SELECT coalesce(sum(CASE WHEN side='debit' THEN amount_minor ELSE -amount_minor END), 0)
              FROM ledger_entries
        `).Scan(&sumPerTxn); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if sumPerTxn != 0 {
			t.Fatalf("system-wide entry sum is not zero: %d", sumPerTxn)
		}

		// Invariant 2: per-account, the materialized posted_minor equals
		// the sum of normal-side-applied entries from ledger_entries.
		rows, err := pool.Query(ctx, `
            SELECT a.id, a.normal_side, b.posted_minor,
                   coalesce(sum(CASE
                       WHEN e.side = a.normal_side THEN e.amount_minor
                       ELSE -e.amount_minor END), 0)
              FROM ledger_accounts a
              JOIN ledger_account_balances b ON b.account_id = a.id
         LEFT JOIN ledger_entries e          ON e.account_id = a.id
          GROUP BY a.id, a.normal_side, b.posted_minor
        `)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id, side string
			var matPosted, computedPosted int64
			if err := rows.Scan(&id, &side, &matPosted, &computedPosted); err != nil {
				t.Fatalf("scan: %v", err)
			}
			if matPosted != computedPosted {
				t.Fatalf("account %s: materialized=%d, computed=%d",
					id, matPosted, computedPosted)
			}
		}
	})
}

// ClearHold captures an active hold: posts the supplied entries in the
// same DB tx, decrements hold_minor by the hold's amount, and marks the
// hold cleared with cleared_txn_id pointing at the new transaction.
func TestStore_ClearHold_PostsAndReleases(t *testing.T) {
	s, entity, _ := dbStore(t)
	ctx := context.Background()
	cash := fund(t, s, entity, money.InUSD(10_000))

	hold, err := s.PlaceHold(ctx, ledger.PlaceHoldRequest{
		AccountID: cash, Amount: money.InUSD(3_000),
	})
	if err != nil {
		t.Fatalf("PlaceHold: %v", err)
	}

	// Capture comes in lower than the hold (real-world: tip not added,
	// gas pump pre-auth vs final, etc.). Hold releases the full $3000;
	// posted balance only moves by the captured $2900.
	expense, err := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountExpense,
		Currency: money.USD, Name: "merchant",
	})
	if err != nil {
		t.Fatalf("create expense: %v", err)
	}

	txn, err := s.ClearHold(ctx, ledger.ClearHoldRequest{
		HoldID: hold.ID, LegalEntityID: entity, Type: ledger.TxnCapture,
		Entries: []ledger.EntryInput{
			{AccountID: expense.ID, Side: ledger.SideDebit, Amount: money.InUSD(2_900)},
			{AccountID: cash, Side: ledger.SideCredit, Amount: money.InUSD(2_900)},
		},
	})
	if err != nil {
		t.Fatalf("ClearHold: %v", err)
	}
	if txn == nil || txn.ID == "" {
		t.Fatalf("ClearHold returned empty txn")
	}

	bal, _ := s.GetBalance(ctx, cash)
	if bal.Posted.Minor() != 7_100 {
		t.Fatalf("posted: want 7100, got %d", bal.Posted.Minor())
	}
	if bal.Hold.Minor() != 0 {
		t.Fatalf("hold: want 0, got %d", bal.Hold.Minor())
	}
	if bal.Available.Minor() != 7_100 {
		t.Fatalf("available: want 7100, got %d", bal.Available.Minor())
	}
}

// ClearHold rejects unbalanced entries before touching any state.
func TestStore_ClearHold_RejectsUnbalanced(t *testing.T) {
	s, entity, _ := dbStore(t)
	ctx := context.Background()
	cash := fund(t, s, entity, money.InUSD(5_000))
	hold, err := s.PlaceHold(ctx, ledger.PlaceHoldRequest{
		AccountID: cash, Amount: money.InUSD(1_000),
	})
	if err != nil {
		t.Fatalf("PlaceHold: %v", err)
	}
	expense, _ := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountExpense, Currency: money.USD, Name: "m",
	})
	if _, err := s.ClearHold(ctx, ledger.ClearHoldRequest{
		HoldID: hold.ID, LegalEntityID: entity, Type: ledger.TxnCapture,
		Entries: []ledger.EntryInput{
			{AccountID: expense.ID, Side: ledger.SideDebit, Amount: money.InUSD(900)},
			{AccountID: cash, Side: ledger.SideCredit, Amount: money.InUSD(800)},
		},
	}); err == nil {
		t.Fatalf("expected unbalanced rejection")
	}
	// Hold should still be active and full.
	b, _ := s.GetBalance(ctx, cash)
	if b.Hold.Minor() != 1_000 {
		t.Fatalf("hold mutated despite rejection: %d", b.Hold.Minor())
	}
}

// ClearHold returns ErrHoldNotActive once the hold has been voided.
func TestStore_ClearHold_RejectsNonActive(t *testing.T) {
	s, entity, _ := dbStore(t)
	ctx := context.Background()
	cash := fund(t, s, entity, money.InUSD(2_000))
	hold, err := s.PlaceHold(ctx, ledger.PlaceHoldRequest{
		AccountID: cash, Amount: money.InUSD(500),
	})
	if err != nil {
		t.Fatalf("PlaceHold: %v", err)
	}
	if err := s.VoidHold(ctx, hold.ID); err != nil {
		t.Fatalf("VoidHold: %v", err)
	}
	expense, _ := s.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity, Type: ledger.AccountExpense, Currency: money.USD, Name: "m",
	})
	_, err = s.ClearHold(ctx, ledger.ClearHoldRequest{
		HoldID: hold.ID, LegalEntityID: entity, Type: ledger.TxnCapture,
		Entries: []ledger.EntryInput{
			{AccountID: expense.ID, Side: ledger.SideDebit, Amount: money.InUSD(500)},
			{AccountID: cash, Side: ledger.SideCredit, Amount: money.InUSD(500)},
		},
	})
	if err == nil {
		t.Fatalf("expected ErrHoldNotActive")
	}
}
