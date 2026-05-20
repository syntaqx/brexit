package auth_engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/syntaqx/brexit/internal/domain/auth_engine"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// fakeIssuer is a minimal cards.Issuer for engine unit tests. It only
// implements the lookups the engine touches; the rest panic so missing
// coverage is loud rather than silently passing.
type fakeIssuer struct {
	byExternal map[string]*cards.Card
	lookupErr  error
}

func (f *fakeIssuer) GetCardByExternalID(_ context.Context, ext string) (*cards.Card, error) {
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	c, ok := f.byExternal[ext]
	if !ok {
		return nil, cards.ErrNotFound
	}
	return c, nil
}
func (f *fakeIssuer) CreateCard(context.Context, cards.CreateCardRequest) (*cards.Card, error) {
	panic("unused")
}
func (f *fakeIssuer) GetCard(context.Context, ids.CardID) (*cards.Card, error) { panic("unused") }
func (f *fakeIssuer) ListCards(context.Context, ids.LegalEntityID, *cards.CardStatus) ([]cards.Card, error) {
	panic("unused")
}
func (f *fakeIssuer) UpdateCard(context.Context, ids.CardID, cards.UpdateCardRequest) (*cards.Card, error) {
	panic("unused")
}
func (f *fakeIssuer) Terminate(context.Context, ids.CardID, string) error { panic("unused") }

// These tests exercise the engine's pre-ledger decline paths only - they
// pass a nil ledger.Store on purpose so any code change that reaches the
// ledger on a non-approve path will nil-pointer here, which is exactly
// the regression we want to catch.
func TestAuthorize_PreLedgerDeclines(t *testing.T) {
	t.Parallel()
	usd := money.Currency("USD")
	active := &cards.Card{
		ExternalID: "lcl_card_active", Status: cards.CardStatusActive,
		FundingAccountID: ids.AccountID("acc_x"), LimitCurrency: usd,
	}
	frozen := &cards.Card{
		ExternalID: "lcl_card_frozen", Status: cards.CardStatusFrozen,
		FundingAccountID: ids.AccountID("acc_x"), LimitCurrency: usd,
	}
	noFunding := &cards.Card{
		ExternalID: "lcl_card_unfunded", Status: cards.CardStatusActive, LimitCurrency: usd,
	}
	wrongCcy := &cards.Card{
		ExternalID: "lcl_card_eur", Status: cards.CardStatusActive,
		FundingAccountID: ids.AccountID("acc_x"), LimitCurrency: money.Currency("EUR"),
	}
	issuer := &fakeIssuer{byExternal: map[string]*cards.Card{
		active.ExternalID:    active,
		frozen.ExternalID:    frozen,
		noFunding.ExternalID: noFunding,
		wrongCcy.ExternalID:  wrongCcy,
	}}
	eng := auth_engine.New(issuer, nil, clock.System{})

	cases := []struct {
		name   string
		token  string
		amount money.Money
		want   auth_engine.DeclineReason
	}{
		{"amount zero", active.ExternalID, money.New(0, usd), auth_engine.DeclineAmountNotPositive},
		{"amount negative", active.ExternalID, money.New(-1, usd), auth_engine.DeclineAmountNotPositive},
		{"card not found", "lcl_card_missing", money.New(100, usd), auth_engine.DeclineCardNotFound},
		{"card frozen", frozen.ExternalID, money.New(100, usd), auth_engine.DeclineCardNotActive},
		{"no funding account", noFunding.ExternalID, money.New(100, usd), auth_engine.DeclineNoFundingAccount},
		{"currency mismatch", wrongCcy.ExternalID, money.New(100, usd), auth_engine.DeclineCurrencyMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := eng.Authorize(context.Background(), auth_engine.AuthRequest{
				CardExternalID: tc.token, Amount: tc.amount,
			})
			if err != nil {
				t.Fatalf("unexpected engine error: %v", err)
			}
			if res.Approved() {
				t.Fatalf("expected decline, got approve")
			}
			if res.DeclineReason != tc.want {
				t.Fatalf("decline reason: want %q got %q", tc.want, res.DeclineReason)
			}
			if res.Latency < 0 {
				t.Errorf("latency negative: %v", res.Latency)
			}
		})
	}
}

func TestAuthorize_InternalErrorOnLookupFault(t *testing.T) {
	t.Parallel()
	boom := errors.New("db kaput")
	issuer := &fakeIssuer{lookupErr: boom}
	eng := auth_engine.New(issuer, nil, clock.System{})
	res, err := eng.Authorize(context.Background(), auth_engine.AuthRequest{
		CardExternalID: "anything", Amount: money.New(100, money.Currency("USD")),
	})
	if err == nil {
		t.Fatalf("expected engine error, got result %+v", res)
	}
	if !errors.Is(err, boom) {
		t.Fatalf("error chain should include lookup fault, got %v", err)
	}
}
