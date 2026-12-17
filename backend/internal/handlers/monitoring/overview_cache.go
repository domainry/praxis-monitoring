package monitoring

import (
	"context"
	"sync"
	"time"
)

// CachedOverviewBuilder wraps BuildOverview with per-tenant Singleflight deduplication
// and a short bounded TTL cache (default 10s, max 2048 tenants) to prevent 1,000-tenant
// console polling stampedes against downstream microservices.
type CachedOverviewBuilder struct {
	capabilities BuildOverviewCapabilities
	ttl          time.Duration
	maxEntries   int

	mu       sync.Mutex
	entries  map[string]cachedOverviewEntry
	inflight map[string]*inflightOverviewCall
}

type cachedOverviewEntry struct {
	value     Overview
	expiresAt time.Time
}

type inflightOverviewCall struct {
	done chan struct{}
	val  Overview
	err  error
}

func NewCachedOverviewBuilder(capabilities BuildOverviewCapabilities, ttl time.Duration, maxEntries int) *CachedOverviewBuilder {
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	if maxEntries <= 0 {
		maxEntries = 2048
	}
	return &CachedOverviewBuilder{
		capabilities: capabilities,
		ttl:          ttl,
		maxEntries:   maxEntries,
		entries:      make(map[string]cachedOverviewEntry),
		inflight:     make(map[string]*inflightOverviewCall),
	}
}

func (b *CachedOverviewBuilder) Build(ctx context.Context, tenantID string, now time.Time) (Overview, error) {
	now = now.UTC()
	b.mu.Lock()
	if entry, ok := b.entries[tenantID]; ok && now.Before(entry.expiresAt) {
		b.mu.Unlock()
		return entry.value, nil
	}
	if call, ok := b.inflight[tenantID]; ok {
		b.mu.Unlock()
		select {
		case <-call.done:
			return call.val, call.err
		case <-ctx.Done():
			return Overview{}, ctx.Err()
		}
	}
	call := &inflightOverviewCall{done: make(chan struct{})}
	b.inflight[tenantID] = call
	b.mu.Unlock()

	val, err := BuildOverview(ctx, b.capabilities, tenantID, now)

	b.mu.Lock()
	call.val = val
	call.err = err
	delete(b.inflight, tenantID)
	if err == nil {
		if len(b.entries) >= b.maxEntries {
			// Evict expired entries first, else evict one arbitrary entry to stay strictly bounded.
			evicted := false
			for k, e := range b.entries {
				if !now.Before(e.expiresAt) {
					delete(b.entries, k)
					evicted = true
				}
			}
			if !evicted {
				for k := range b.entries {
					delete(b.entries, k)
					break
				}
			}
		}
		b.entries[tenantID] = cachedOverviewEntry{value: val, expiresAt: now.Add(b.ttl)}
	}
	close(call.done)
	b.mu.Unlock()

	return val, err
}
