package aidiagnosis

import (
	"container/list"
	"sync"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

const (
	defaultCacheMaxEntries = 256
	hardMaxCacheEntries    = 4096
	defaultCacheTTL        = 5 * time.Minute
	hardMaxCacheTTL        = 30 * time.Minute
)

type cacheEntry struct {
	key       string
	advisory  domain.AIDiagnosisAdvisory
	expiresAt time.Time
}

type BoundedCache struct {
	maxEntries int
	ttl        time.Duration

	mu      sync.Mutex
	order   *list.List
	entries map[string]*list.Element
}

func NewBoundedCache(maxEntries int, ttl time.Duration) *BoundedCache {
	if maxEntries <= 0 {
		maxEntries = defaultCacheMaxEntries
	}
	if maxEntries > hardMaxCacheEntries {
		maxEntries = hardMaxCacheEntries
	}
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	if ttl > hardMaxCacheTTL {
		ttl = hardMaxCacheTTL
	}
	return &BoundedCache{
		maxEntries: maxEntries,
		ttl:        ttl,
		order:      list.New(),
		entries:    make(map[string]*list.Element),
	}
}

func (cache *BoundedCache) Get(key string, now time.Time) (domain.AIDiagnosisAdvisory, bool) {
	if cache == nil || key == "" || now.IsZero() {
		return domain.AIDiagnosisAdvisory{}, false
	}
	now = now.UTC()
	cache.mu.Lock()
	defer cache.mu.Unlock()

	element, exists := cache.entries[key]
	if !exists {
		return domain.AIDiagnosisAdvisory{}, false
	}
	entry := element.Value.(*cacheEntry)
	if !now.Before(entry.expiresAt) {
		cache.order.Remove(element)
		delete(cache.entries, key)
		return domain.AIDiagnosisAdvisory{}, false
	}
	cache.order.MoveToFront(element)
	cloned := domain.CloneAIDiagnosisAdvisory(entry.advisory)
	cloned.Cached = true
	return cloned, true
}

func (cache *BoundedCache) Put(key string, advisory domain.AIDiagnosisAdvisory, now time.Time) {
	if cache == nil || key == "" || now.IsZero() ||
		advisory.Classification != domain.AIDiagnosisClassificationInference || !advisory.AdvisoryOnly {
		return
	}
	now = now.UTC()
	expiresAt := now.Add(cache.ttl)
	stored := domain.CloneAIDiagnosisAdvisory(advisory)
	stored.Cached = false

	cache.mu.Lock()
	defer cache.mu.Unlock()

	if element, exists := cache.entries[key]; exists {
		entry := element.Value.(*cacheEntry)
		entry.advisory = stored
		entry.expiresAt = expiresAt
		cache.order.MoveToFront(element)
		return
	}

	cache.evictExpiredLocked(now)
	for cache.order.Len() >= cache.maxEntries {
		oldest := cache.order.Back()
		if oldest == nil {
			break
		}
		cache.order.Remove(oldest)
		delete(cache.entries, oldest.Value.(*cacheEntry).key)
	}

	element := cache.order.PushFront(&cacheEntry{
		key:       key,
		advisory:  stored,
		expiresAt: expiresAt,
	})
	cache.entries[key] = element
}

func (cache *BoundedCache) Len() int {
	if cache == nil {
		return 0
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.order.Len()
}

func (cache *BoundedCache) evictExpiredLocked(now time.Time) {
	for element := cache.order.Back(); element != nil; {
		prev := element.Prev()
		entry := element.Value.(*cacheEntry)
		if !now.Before(entry.expiresAt) {
			cache.order.Remove(element)
			delete(cache.entries, entry.key)
		}
		element = prev
	}
}
