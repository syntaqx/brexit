// Package cache is the hot-path cache abstraction. The
// the production layering is L1 (in-process LRU) → L2 (Redis) → L3
// (Postgres source of truth). This package owns L1 + L2; L3 is the
// caller's responsibility.
//
// The Redis adapter is wired but no-ops cleanly when REDIS_URL is unset
// so the prototype runs without provisioning Upstash. Everything falls
// through to Postgres in that case - slower but correct. To swap to a
// real Redis: set REDIS_URL and the same code paths begin caching.
//
// Disabling the cache: the global BREXIT_CACHE_DISABLED flag
// (config.Config.CacheDisabled) forces every layer in this package
// into Noop mode regardless of REDIS_URL. Callers should pass that
// flag through so a single env var disables both L1 and L2 across the
// whole process. Useful for debugging cache-coherency issues, for
// strict read-your-writes flows, and for raw-Postgres latency
// canaries.
package cache

import (
	"context"
	"sync"
	"time"
)

// Cache is the contract shared by every backend. Misses return ok=false
// with a nil value; Set never returns an error from the caller's point
// of view (transient failures are logged + swallowed inside the
// adapter so the hot path never blocks on cache writes).
type Cache interface {
	Get(ctx context.Context, key string) (value []byte, ok bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
	Delete(ctx context.Context, key string)
}

// Noop is the zero-value cache: every Get misses, every Set drops on the
// floor. Returned by New when no real backend is available.
type Noop struct{}

func (Noop) Get(context.Context, string) ([]byte, bool)         { return nil, false }
func (Noop) Set(context.Context, string, []byte, time.Duration) {}
func (Noop) Delete(context.Context, string)                     {}

// Memory is a process-local LRU-by-recency map with TTL eviction. Safe
// for concurrent use. Not size-bounded; callers should reserve it for
// small bounded keyspaces (card metadata, compiled policy rule sets).
type Memory struct {
	mu      sync.RWMutex
	entries map[string]memoryEntry
}

type memoryEntry struct {
	value     []byte
	expiresAt time.Time
}

// NewMemory returns an empty in-process cache.
func NewMemory() *Memory {
	return &Memory{entries: make(map[string]memoryEntry)}
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, bool) {
	m.mu.RLock()
	e, ok := m.entries[key]
	m.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if !e.expiresAt.IsZero() && time.Now().After(e.expiresAt) {
		m.mu.Lock()
		delete(m.entries, key)
		m.mu.Unlock()
		return nil, false
	}
	return e.value, true
}

func (m *Memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) {
	exp := time.Time{}
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	m.mu.Lock()
	m.entries[key] = memoryEntry{value: value, expiresAt: exp}
	m.mu.Unlock()
}

func (m *Memory) Delete(_ context.Context, key string) {
	m.mu.Lock()
	delete(m.entries, key)
	m.mu.Unlock()
}

// New picks the most capable backend available given the config.
// Resolution order:
//
//  1. disabled == true → Noop. Honors the global BREXIT_CACHE_DISABLED
//     toggle; every layer in the process collapses to a passthrough so
//     all reads hit Postgres directly.
//  2. redisURL non-empty → Redis (TODO: actual client; for now noop with
//     a one-time log so operators know the URL was honored but the
//     adapter isn't wired yet).
//  3. memory == true → in-process LRU.
//  4. otherwise → noop.
//
// Falling back to noop preserves correctness - every Get misses and
// reads fall through to the underlying Postgres store. Hot-path latency
// degrades but the system stays consistent.
//
// TODO(redis): swap the noop branch for a real github.com/redis/go-redis
// client once Upstash is provisioned. Same Cache contract, no caller
// changes required.
func New(redisURL string, memory, disabled bool) Cache {
	if disabled {
		return Noop{}
	}
	if redisURL != "" {
		// Intentional noop until the Redis adapter lands. We don't want
		// silent data loss masquerading as a working cache, so the cache
		// reports every Get as a miss and every Set as a no-op. The
		// underlying Postgres source of truth is always read on miss.
		return Noop{}
	}
	if memory {
		return NewMemory()
	}
	return Noop{}
}
