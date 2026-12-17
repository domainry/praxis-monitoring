package prometheuspipeline

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPipelineQueryUsesActualScrapeFreshnessForEveryInstance(t *testing.T) {
	expression := pipelineQuery(map[string]string{"prometheus": "prometheus", "alertmanager": "alertmanager"}, 60*time.Second)
	if !strings.Contains(expression, `min by (job) (timestamp(up{job=~"alertmanager|prometheus"})) >= (time() - 60)`) {
		t.Fatal("pipeline query did not guard job health with the oldest scrape timestamp")
	}
}

func TestParseResponsePopulatesFreshnessDataSourceAndMissingComponents(t *testing.T) {
	now := time.Date(2026, time.December, 17, 12, 0, 0, 0, time.UTC)
	jobs := map[string]string{
		"prometheus": "prometheus", "alertmanager": "alertmanager",
		"collector": "otel-collector", "tempo": "tempo", "loki": "loki", "grafana": "grafana",
	}
	payload := []byte(`{"status":"success","data":{"resultType":"vector","result":[` +
		`{"metric":{"job":"prometheus"},"value":[1797508790,"1"]},` +
		`{"metric":{"job":"alertmanager"},"value":[1797508790,"0"]}` +
		`]}}`)
	snap, err := parseResponse(payload, jobs, 90*time.Second, now)
	if err != nil {
		t.Fatalf("parseResponse failed: %v", err)
	}
	if snap.DataSource != "prometheus" {
		t.Fatalf("DataSource = %q, want prometheus", snap.DataSource)
	}
	if snap.LastSuccessAt.IsZero() {
		t.Fatal("expected LastSuccessAt to be set")
	}
	if !snap.Stale || len(snap.MissingComponents) != 5 {
		t.Fatalf("expected stale=true with 5 missing/unavailable components, got stale=%v missing=%v", snap.Stale, snap.MissingComponents)
	}
}

func TestSharedEndpointSupportsDynamicTenantsWithXScopeOrgID(t *testing.T) {
	now := time.Date(2026, time.December, 17, 14, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	seenOrgs := map[string]int{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		org := r.Header.Get("X-Scope-OrgID")
		mu.Lock()
		seenOrgs[org]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[` +
			`{"metric":{"job":"prometheus"},"value":[1797515990,"1"]},` +
			`{"metric":{"job":"alertmanager"},"value":[1797515990,"1"]},` +
			`{"metric":{"job":"otel-collector"},"value":[1797515990,"1"]},` +
			`{"metric":{"job":"tempo"},"value":[1797515990,"1"]},` +
			`{"metric":{"job":"loki"},"value":[1797515990,"1"]},` +
			`{"metric":{"job":"grafana"},"value":[1797515990,"1"]}` +
			`]}}`))
	}))
	defer srv.Close()

	client, err := Open(Config{
		Development:        true,
		SharedEndpoint:     srv.URL,
		SharedNetworkScope: "loopback_development",
		Timeout:            2 * time.Second,
	}, nil)
	if err != nil {
		t.Fatalf("open shared client: %v", err)
	}

	for _, tenant := range []string{"tenant-0001", "tenant-0500", "tenant-1001"} {
		snap, readErr := client.Read(context.Background(), tenant, now)
		if readErr != nil {
			t.Fatalf("read for %s failed: %v", tenant, readErr)
		}
		if snap.Stale || len(snap.MissingComponents) != 0 {
			t.Fatalf("expected healthy non-stale snapshot for %s, got %+v", tenant, snap)
		}
	}
	if len(seenOrgs) != 3 || seenOrgs["tenant-1001"] != 1 {
		t.Fatalf("expected 3 distinct X-Scope-OrgID headers, got %v", seenOrgs)
	}
}
