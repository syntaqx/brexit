// Package cached is the L1 hot-path cache decorator for cards.Issuer.
//
// The authorization hot path runs three tiers of
// reads against card metadata: L1 in-process LRU (<1ms), L2 Redis
// (<5ms), L3 Postgres (<20ms). Each cmd/webhooks process gets one of
// these decorators wrapping its resolved issuer; concurrent
// authorizations for the same card collapse to a single underlying
// lookup via singleflight, and warm hits return without touching the
// network.
//
// Cache invalidation is write-through: every mutating call on the
// underlying issuer (CreateCard, UpdateCard, Terminate) evicts both
// the by-ID and by-external-ID entries for the affected card so a
// subsequent auth sees the post-write state.
//
// TTL is short on purpose (60s default). Card metadata rarely changes
// outside our own writes, and operator changes via the API hit the
// invalidation path; the TTL exists only to bound the impact of an
// out-of-band mutation we missed (e.g. a Lithic-side change that
// arrives via webhook).
package cached

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// Issuer wraps an inner cards.Issuer with an in-process card-metadata
// cache. Safe for concurrent use across all hot-path goroutines.
type Issuer struct {
	inner cards.Issuer
	ttl   time.Duration

	mu          sync.RWMutex
	byID        map[ids.CardID]entry
	byExternal  map[string]entry
	singleByID  singleflight.Group
	singleByExt singleflight.Group
}

type entry struct {
	card      *cards.Card
	expiresAt time.Time
}

var _ cards.Issuer = (*Issuer)(nil)

// New returns a caching decorator around inner with the supplied TTL.
// A ttl of 0 or negative disables the cache (every call passes through)
// - useful for tests that need deterministic underlying calls.
func New(inner cards.Issuer, ttl time.Duration) *Issuer {
	return &Issuer{
		inner:      inner,
		ttl:        ttl,
		byID:       make(map[ids.CardID]entry),
		byExternal: make(map[string]entry),
	}
}

// CreateCard delegates and caches the resulting card.
func (i *Issuer) CreateCard(ctx context.Context, req cards.CreateCardRequest) (*cards.Card, error) {
	card, err := i.inner.CreateCard(ctx, req)
	if err != nil {
		return nil, err
	}
	i.put(card)
	return card, nil
}

// GetCard returns by Brexit-side ID. Cached.
func (i *Issuer) GetCard(ctx context.Context, id ids.CardID) (*cards.Card, error) {
	if c, ok := i.getByID(id); ok {
		return c, nil
	}
	v, err, _ := i.singleByID.Do(string(id), func() (any, error) {
		return i.inner.GetCard(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	card := v.(*cards.Card)
	if card != nil {
		i.put(card)
	}
	return card, nil
}

// GetCardByExternalID is the hot-path read. Cached + singleflighted so
// a burst of concurrent authorizations for the same card hits the
// underlying issuer at most once.
func (i *Issuer) GetCardByExternalID(ctx context.Context, externalID string) (*cards.Card, error) {
	if c, ok := i.getByExternal(externalID); ok {
		return c, nil
	}
	v, err, _ := i.singleByExt.Do(externalID, func() (any, error) {
		return i.inner.GetCardByExternalID(ctx, externalID)
	})
	if err != nil {
		return nil, err
	}
	card := v.(*cards.Card)
	if card != nil {
		i.put(card)
	}
	return card, nil
}

// ListCards is intentionally NOT cached: result sets are unbounded
// per-entity and rarely on the hot path.
func (i *Issuer) ListCards(ctx context.Context, entityID ids.LegalEntityID, status *cards.CardStatus) ([]cards.Card, error) {
	return i.inner.ListCards(ctx, entityID, status)
}

// UpdateCard invalidates cached entries on the affected card after the
// underlying write succeeds.
func (i *Issuer) UpdateCard(ctx context.Context, id ids.CardID, req cards.UpdateCardRequest) (*cards.Card, error) {
	card, err := i.inner.UpdateCard(ctx, id, req)
	if err != nil {
		// Invalidate on the way out anyway - a partial failure could
		// have updated remote state even when the call errored.
		i.invalidateByID(id)
		return nil, err
	}
	i.put(card)
	return card, nil
}

// Terminate invalidates the by-ID and any by-external entries that map
// to it. We must look up the external ID before delegating because the
// underlying issuer may stop returning the card afterward.
func (i *Issuer) Terminate(ctx context.Context, id ids.CardID, reason string) error {
	externalID := i.lookupExternalID(id)
	if err := i.inner.Terminate(ctx, id, reason); err != nil {
		return err
	}
	i.invalidateByID(id)
	if externalID != "" {
		i.invalidateByExternal(externalID)
	}
	return nil
}

// ---- cache helpers ----

func (i *Issuer) getByID(id ids.CardID) (*cards.Card, bool) {
	if i.ttl <= 0 {
		return nil, false
	}
	i.mu.RLock()
	e, ok := i.byID[id]
	i.mu.RUnlock()
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.card, true
}

func (i *Issuer) getByExternal(externalID string) (*cards.Card, bool) {
	if i.ttl <= 0 {
		return nil, false
	}
	i.mu.RLock()
	e, ok := i.byExternal[externalID]
	i.mu.RUnlock()
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.card, true
}

func (i *Issuer) put(card *cards.Card) {
	if i.ttl <= 0 || card == nil {
		return
	}
	exp := time.Now().Add(i.ttl)
	e := entry{card: card, expiresAt: exp}
	i.mu.Lock()
	i.byID[card.ID] = e
	if card.ExternalID != "" {
		i.byExternal[card.ExternalID] = e
	}
	i.mu.Unlock()
}

func (i *Issuer) lookupExternalID(id ids.CardID) string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	if e, ok := i.byID[id]; ok && e.card != nil {
		return e.card.ExternalID
	}
	return ""
}

func (i *Issuer) invalidateByID(id ids.CardID) {
	i.mu.Lock()
	delete(i.byID, id)
	i.mu.Unlock()
}

func (i *Issuer) invalidateByExternal(externalID string) {
	i.mu.Lock()
	delete(i.byExternal, externalID)
	i.mu.Unlock()
}

// Invalidate evicts all entries for the supplied card ID and external
// ID. Exposed so the API layer can invalidate after out-of-band
// mutations the decorator can't observe (webhook-driven status flips
// landing in cmd/webhooks while cmd/api holds its own cache).
func (i *Issuer) Invalidate(id ids.CardID, externalID string) {
	i.invalidateByID(id)
	if externalID != "" {
		i.invalidateByExternal(externalID)
	}
}
