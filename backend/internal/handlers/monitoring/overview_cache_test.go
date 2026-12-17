package monitoring

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type countingCapabilities struct {
	collectCalls atomic.Int32
	delay        time.Duration
}

func (c *countingCapabilities) Collect(ctx context.Context, tenantID string) []domain.TargetSnapshot {
	c.collectCalls.Add(1)
	if c.delay > 0 {
		time.Sleep(c.delay)
	}
	return []domain.TargetSnapshot{}
}

func (c *countingCapabilities) ListActive(ctx context.Context, tenantID string) ([]domain.ActiveAlert, error) {
	return []domain.ActiveAlert{}, nil
}

func (c *countingCapabilities) Read(ctx context.Context, tenantID string, now time.Time) (domain.PipelineSnapshot, error) {
	return domain.EmptyPipeline(domain.PipelineNotConfigured, now), domain.ErrPipelineNotConfigured
}

func TestCachedOverviewBuilderSingleflightAndTenantIsolation(t *testing.T) {
	caps := &countingCapabilities{delay: 25 * time.Millisecond}
	builder := NewCachedOverviewBuilder(caps, 10*time.Second, 1024)
	now := time.Date(2026, time.December, 17, 14, 0, 0, 0, time.UTC)

	// 20 concurrent requests for tenant-a must coalesce into 1 backend fan-out
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := builder.Build(context.Background(), "tenant-a", now); err != nil {
				t.Errorf("build failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := caps.collectCalls.Load(); got != 1 {
		t.Fatalf("expected singleflight to coalesce 20 concurrent calls into 1, got %d", got)
	}

	// Within TTL, cached hit -> still 1 call
	if _, err := builder.Build(context.Background(), "tenant-a", now.Add(5*time.Second)); err != nil {
		t.Fatalf("cached build failed: %v", err)
	}
	if got := caps.collectCalls.Load(); got != 1 {
		t.Fatalf("expected cache hit within TTL, got %d calls", got)
	}

	// Different tenant -> separate cache key -> 2nd call
	if _, err := builder.Build(context.Background(), "tenant-b", now.Add(5*time.Second)); err != nil {
		t.Fatalf("tenant-b build failed: %v", err)
	}
	if got := caps.collectCalls.Load(); got != 2 {
		t.Fatalf("expected tenant-b to miss cache, got %d calls", got)
	}

	// After TTL expiry -> 3rd call
	if _, err := builder.Build(context.Background(), "tenant-a", now.Add(11*time.Second)); err != nil {
		t.Fatalf("post-TTL build failed: %v", err)
	}
	if got := caps.collectCalls.Load(); got != 3 {
		t.Fatalf("expected cache miss after TTL, got %d calls", got)
	}
}
