package ledger_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// ---- generators ----

func genCurrency(t *rapid.T) money.Currency {
	return rapid.SampledFrom([]money.Currency{money.USD, money.EUR, money.GBP, money.BXP}).Draw(t, "currency")
}

func genSide(t *rapid.T) ledger.NormalSide {
	return rapid.SampledFrom([]ledger.NormalSide{ledger.SideDebit, ledger.SideCredit}).Draw(t, "side")
}

// genBalancedEntries draws a random count of accounts and currencies, then
// constructs a set of entries that is guaranteed to balance: for each
// currency in play, we mirror every random debit with a matching credit on
// some other account.
func genBalancedEntries(t *rapid.T) []ledger.EntryInput {
	// 1-3 currencies, 2-6 accounts per currency, 1-4 entries per currency.
	currencies := rapid.SliceOfNDistinct(
		rapid.SampledFrom([]money.Currency{money.USD, money.EUR, money.GBP, money.BXP}),
		1, 3,
		func(c money.Currency) money.Currency { return c },
	).Draw(t, "currencies")

	var entries []ledger.EntryInput
	for _, c := range currencies {
		nAccts := rapid.IntRange(2, 6).Draw(t, "n_accts")
		accts := make([]ids.AccountID, nAccts)
		for i := range accts {
			accts[i] = ids.NewAccountID()
		}
		pairs := rapid.IntRange(1, 4).Draw(t, "n_pairs")
		for p := 0; p < pairs; p++ {
			amount := rapid.Int64Range(1, 1_000_000).Draw(t, "amount")
			// Pick two distinct accounts: one debit, one credit.
			i := rapid.IntRange(0, nAccts-1).Draw(t, "i")
			j := rapid.IntRange(0, nAccts-1).Draw(t, "j")
			if j == i {
				j = (i + 1) % nAccts
			}
			entries = append(entries,
				ledger.EntryInput{AccountID: accts[i], Side: ledger.SideDebit, Amount: money.New(amount, c)},
				ledger.EntryInput{AccountID: accts[j], Side: ledger.SideCredit, Amount: money.New(amount, c)},
			)
		}
	}
	rapid.Permutation(entries).Draw(t, "shuffle")
	return entries
}

// ---- property tests ----

// Property: ValidateBalanced accepts every set of entries we generate
// through the balanced generator.
func TestProp_BalancedAccepted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		entries := genBalancedEntries(t)
		if err := ledger.ValidateBalanced(entries); err != nil {
			t.Fatalf("expected balanced entries to validate, got %v", err)
		}
	})
}

// Property: injecting a single extra debit (or credit) on any currency
// breaks the invariant. ValidateBalanced must reject.
func TestProp_PerturbationRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		entries := genBalancedEntries(t)
		// Pick any entry's currency and add one unsymmetric entry.
		victim := entries[rapid.IntRange(0, len(entries)-1).Draw(t, "victim")]
		extra := ledger.EntryInput{
			AccountID: ids.NewAccountID(),
			Side:      victim.Side,
			Amount:    money.New(1, victim.Amount.Currency()),
		}
		broken := append([]ledger.EntryInput{}, entries...)
		broken = append(broken, extra)
		if err := ledger.ValidateBalanced(broken); err == nil {
			t.Fatalf("expected unbalanced entries to fail validation")
		}
	})
}

// Property: SignedAmount + AppliedDelta agree on the meaning of a side.
// For an account with normal=debit, a debit entry should increase posted
// balance by +amount; a credit should decrease by amount. Mirror for
// normal=credit.
func TestProp_AppliedDeltaSemantics(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		normal := genSide(t)
		entry := genSide(t)
		amount := rapid.Int64Range(1, 1_000_000).Draw(t, "amount")
		delta := ledger.AppliedDelta(normal, entry, amount)
		switch {
		case normal == entry && delta != amount:
			t.Fatalf("same-side: expected +%d, got %d", amount, delta)
		case normal != entry && delta != -amount:
			t.Fatalf("opposite-side: expected -%d, got %d", amount, delta)
		}
	})
}

// Property: a transaction with fewer than two entries always fails.
func TestProp_TooFewEntries(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 1).Draw(t, "n")
		var entries []ledger.EntryInput
		for i := 0; i < n; i++ {
			entries = append(entries, ledger.EntryInput{
				AccountID: ids.NewAccountID(),
				Side:      genSide(t),
				Amount:    money.New(rapid.Int64Range(1, 1000).Draw(t, "amt"), genCurrency(t)),
			})
		}
		if err := ledger.ValidateBalanced(entries); err == nil {
			t.Fatalf("expected len<2 to fail validation")
		}
	})
}

// Property: non-positive amounts are always rejected, regardless of
// otherwise-balanced shape.
func TestProp_NonPositiveRejected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		amt := rapid.Int64Range(-1_000_000, 0).Draw(t, "amt")
		c := genCurrency(t)
		a, b := ids.NewAccountID(), ids.NewAccountID()
		entries := []ledger.EntryInput{
			{AccountID: a, Side: ledger.SideDebit, Amount: money.New(amt, c)},
			{AccountID: b, Side: ledger.SideCredit, Amount: money.New(amt, c)},
		}
		if err := ledger.ValidateBalanced(entries); err == nil {
			t.Fatalf("expected non-positive amount to fail validation")
		}
	})
}
