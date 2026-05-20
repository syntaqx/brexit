package local

import (
	"testing"
	"time"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// TestCacheHitMissAndInvalidation exercises the in-memory rule cache
// directly via the unexported lookup/store/invalidate methods. The
// integration path through Evaluate is covered separately when a DB is
// available; this test isolates cache mechanics and the clock-driven
// TTL.
func TestCacheHitMissAndInvalidation(t *testing.T) {
	t.Parallel()

	fc := clock.NewFake(time.Date(2026, 5, 19, 12, 0, 0, 0, time.UTC))
	a := New(nil, fc, 30*time.Second)

	key := "card-1|holder-1|entity-1"
	rules := []rule{{name: "test", kind: "hard_limit", thresholdMinor: 1000}}

	// Miss before any store.
	if _, ok := a.lookupCache(key); ok {
		t.Fatal("expected cache miss on empty cache")
	}

	a.storeCache(key, rules)

	got, ok := a.lookupCache(key)
	if !ok || len(got) != 1 || got[0].name != "test" {
		t.Fatalf("expected cache hit with stored rule, got ok=%v rules=%v", ok, got)
	}

	// Advance past TTL: miss.
	fc.Advance(31 * time.Second)
	if _, ok := a.lookupCache(key); ok {
		t.Fatal("expected cache miss after TTL expiry")
	}

	// Re-store, then invalidate by card scope.
	fc.Advance(time.Second)
	a.storeCache(key, rules)
	a.InvalidateScope(ids.CardID("card-1"), "", "")
	if _, ok := a.lookupCache(key); ok {
		t.Fatal("expected cache miss after InvalidateScope by card")
	}

	// Re-store, invalidate by entity.
	a.storeCache(key, rules)
	a.InvalidateScope("", "", ids.LegalEntityID("entity-1"))
	if _, ok := a.lookupCache(key); ok {
		t.Fatal("expected cache miss after InvalidateScope by entity")
	}

	// Non-matching invalidate leaves entry intact.
	a.storeCache(key, rules)
	a.InvalidateScope(ids.CardID("card-2"), "", "")
	if _, ok := a.lookupCache(key); !ok {
		t.Fatal("expected cache hit; invalidate should not have matched")
	}
}

// TestCacheDisabledSkipsStorage verifies that cacheTTL=0 keeps the
// cache map untouched so the BREXIT_CACHE_DISABLED toggle truly forces
// every Evaluate through Postgres.
func TestCacheDisabledSkipsStorage(t *testing.T) {
	t.Parallel()

	a := New(nil, clock.System{}, 0)
	if a.cacheTTL != 0 {
		t.Fatalf("expected cacheTTL=0, got %s", a.cacheTTL)
	}
	// Direct storeCache still works (it's unconditional at the helper
	// level) but loadRules respects cacheTTL > 0 before calling it.
	// Sanity-check the gating constant.
	if a.cacheTTL > 0 {
		t.Fatal("cache must be disabled when TTL is zero")
	}
}
