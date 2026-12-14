package prometheuspipeline

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type stubTokenIssuer struct{}

func (stubTokenIssuer) Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error) {
	return serviceidentity.Token{}, nil
}

func writePrometheusRegistryForTest(t *testing.T, endpoint string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prometheus.json")
	content := `{
		"freshness_seconds": 90,
		"tenants": [{
			"tenant_id": "tenant-a",
			"endpoint": "` + endpoint + `",
			"audience": "",
			"network_scope": "loopback_development",
			"jobs": {
				"prometheus": "prometheus",
				"alertmanager": "alertmanager",
				"collector": "otel-collector",
				"tempo": "tempo",
				"loki": "loki",
				"grafana": "grafana"
			}
		}]
	}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write prometheus registry: %v", err)
	}
	return path
}

func TestQueryExemplarSelectsFreshestValidatedTraceAndIgnoresInvalidOrOutOfWindow(t *testing.T) {
	now := time.Date(2026, time.December, 13, 12, 0, 0, 0, time.UTC)
	var receivedQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_exemplars" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		receivedQuery = r.FormValue("query")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "success",
			"data": [{
				"seriesLabels": {"__name__": "praxis_monitoring_http_request_duration_seconds_bucket", "job": "praxis-control"},
				"exemplars": [
					{"labels": {"trace_id": "00000000000000000000000000000000", "span_id": "0123456789abcdef"}, "value": "0.9", "timestamp": 1797163195.0},
					{"labels": {"trace_id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "span_id": "1111111111111111"}, "value": "0.1", "timestamp": 1797162500.0},
					{"labels": {"trace_id": "0123456789abcdef0123456789abcdef", "span_id": "fedcba9876543210", "tenant_id": "ignored"}, "value": "0.42", "timestamp": 1797163190.5},
					{"labels": {"trace_id": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "span_id": "2222222222222222"}, "value": "0.99", "timestamp": 1797164000.0}
				]
			}]
		}`))
	}))
	defer server.Close()

	registry := writePrometheusRegistryForTest(t, server.URL)
	client, err := Open(Config{Development: true, RegistryFile: registry, Timeout: 5 * time.Second}, stubTokenIssuer{})
	if err != nil {
		t.Fatalf("open prometheus client: %v", err)
	}

	exemplar, err := client.QueryExemplar(context.Background(), "tenant-a", domain.ExemplarLookupRequest{
		Service:  "praxis-control",
		StartsAt: now.Add(-15 * time.Minute),
		EndsAt:   now,
	})
	if err != nil {
		t.Fatalf("query exemplar: %v", err)
	}
	if receivedQuery != `{job="praxis-control",__name__=~".+_bucket"}` {
		t.Fatalf("unexpected PromQL selector: %q", receivedQuery)
	}
	if exemplar.TraceID != "0123456789abcdef0123456789abcdef" || exemplar.SpanID != "fedcba9876543210" {
		t.Fatalf("unexpected exemplar: %+v", exemplar)
	}

	// Unconfigured tenant returns ErrPipelineNotConfigured.
	if _, err := client.QueryExemplar(context.Background(), "tenant-other", domain.ExemplarLookupRequest{
		Service:  "praxis-control",
		StartsAt: now.Add(-15 * time.Minute),
		EndsAt:   now,
	}); !errors.Is(err, domain.ErrPipelineNotConfigured) {
		t.Fatalf("expected ErrPipelineNotConfigured, got %v", err)
	}
}

func TestParseExemplarResponseRejectsUnknownFieldsAndReturnsNotFoundWhenEmpty(t *testing.T) {
	now := time.Date(2026, time.December, 13, 12, 0, 0, 0, time.UTC)
	if _, err := parseExemplarResponse([]byte(`{"status":"success","data":[]}`), now.Add(-time.Minute), now); !errors.Is(err, domain.ErrExemplarNotFound) {
		t.Fatalf("expected ErrExemplarNotFound, got %v", err)
	}
	if _, err := parseExemplarResponse([]byte(`{"status":"success","extra":true,"data":[]}`), now.Add(-time.Minute), now); !errors.Is(err, domain.ErrPipelineUnavailable) {
		t.Fatalf("expected ErrPipelineUnavailable for unknown field, got %v", err)
	}
}
