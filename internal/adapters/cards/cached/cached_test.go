package cached

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

type fakeIssuer struct {
	mu                sync.Mutex
	card              *cards.Card
	getByExternalHits atomic.Int64
	getByIDHits       atomic.Int64
	err               error
	delay             time.Duration
}

func (f *fakeIssuer) CreateCard(_ context.Context, _ cards.CreateCardRequest) (*cards.Card, error) {
	return f.card, f.err
}

func (f *fakeIssuer) GetCard(_ context.Context, _ ids.CardID) (*cards.Card, error) {
	f.getByIDHits.Add(1)
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.card, f.err
}

func (f *fakeIssuer) GetCardByExternalID(_ context.Context, _ string) (*cards.Card, error) {
	f.getByExternalHits.Add(1)
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.card, f.err
}

func (f *fakeIssuer) ListCards(_ context.Context, _ ids.LegalEntityID, _ *cards.CardStatus) ([]cards.Card, error) {
	return nil, nil
}
func (f *fakeIssuer) UpdateCard(_ context.Context, _ ids.CardID, _ cards.UpdateCardRequest) (*cards.Card, error) {
	return f.card, f.err
}
func (f *fakeIssuer) Terminate(_ context.Context, _ ids.CardID, _ string) error { return f.err }

func newCard() *cards.Card {
	return &cards.Card{
		ID:            ids.CardID("crd_test"),
		ExternalID:    "lcl_card_xyz",
		Status:        cards.CardStatusActive,
		LimitCurrency: money.USD,
	}
}

func TestIssuer_CachesByExternalID(t *testing.T) {
	f := &fakeIssuer{card: newCard()}
	c := New(f, time.Minute)

	ctx := context.Background()
	for i := 0; i < 10; i++ {
		if _, err := c.GetCardByExternalID(ctx, "lcl_card_xyz"); err != nil {
			t.Fatalf("get: %v", err)
		}
	}
	if got := f.getByExternalHits.Load(); got != 1 {
		t.Fatalf("expected 1 underlying call, got %d", got)
	}
}

func TestIssuer_CachesByID(t *testing.T) {
	f := &fakeIssuer{card: newCard()}
	c := New(f, time.Minute)

	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := c.GetCard(ctx, ids.CardID("crd_test")); err != nil {
			t.Fatalf("get: %v", err)
		}
	}
	if got := f.getByIDHits.Load(); got != 1 {
		t.Fatalf("expected 1 underlying call, got %d", got)
	}
}

func TestIssuer_TTLZeroDisablesCache(t *testing.T) {
	f := &fakeIssuer{card: newCard()}
	c := New(f, 0)

	ctx := context.Background()
	for i := 0; i < 3; i++ {
		_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")
	}
	if got := f.getByExternalHits.Load(); got != 3 {
		t.Fatalf("expected pass-through (3 calls), got %d", got)
	}
}

func TestIssuer_TTLExpires(t *testing.T) {
	f := &fakeIssuer{card: newCard()}
	c := New(f, 10*time.Millisecond)

	ctx := context.Background()
	_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")
	time.Sleep(15 * time.Millisecond)
	_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")

	if got := f.getByExternalHits.Load(); got != 2 {
		t.Fatalf("expected 2 calls (TTL expired), got %d", got)
	}
}

func TestIssuer_SingleflightCollapsesConcurrentMisses(t *testing.T) {
	f := &fakeIssuer{card: newCard(), delay: 50 * time.Millisecond}
	c := New(f, time.Minute)

	ctx := context.Background()
	var wg sync.WaitGroup
	const n = 25
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")
		}()
	}
	wg.Wait()

	if got := f.getByExternalHits.Load(); got != 1 {
		t.Fatalf("expected singleflight to collapse 25 concurrent misses to 1 call, got %d", got)
	}
}

func TestIssuer_UpdateInvalidates(t *testing.T) {
	f := &fakeIssuer{card: newCard()}
	c := New(f, time.Minute)

	ctx := context.Background()
	_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")
	_, _ = c.UpdateCard(ctx, ids.CardID("crd_test"), cards.UpdateCardRequest{})
	// UpdateCard writes the fresh card into the cache, so the next read
	// is still served warm; the invariant we care about is just that an
	// out-of-band failed write evicts.
	f.err = errors.New("vendor down")
	_, _ = c.UpdateCard(ctx, ids.CardID("crd_test"), cards.UpdateCardRequest{})
	f.err = nil
	_, _ = c.GetCard(ctx, ids.CardID("crd_test"))

	if got := f.getByIDHits.Load(); got != 1 {
		t.Fatalf("expected one underlying GetCard after invalidation, got %d", got)
	}
}

func TestIssuer_TerminateInvalidatesExternal(t *testing.T) {
	f := &fakeIssuer{card: newCard()}
	c := New(f, time.Minute)

	ctx := context.Background()
	_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")
	if err := c.Terminate(ctx, ids.CardID("crd_test"), "lost"); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	_, _ = c.GetCardByExternalID(ctx, "lcl_card_xyz")

	if got := f.getByExternalHits.Load(); got != 2 {
		t.Fatalf("expected fresh underlying read after Terminate, got %d calls", got)
	}
}
