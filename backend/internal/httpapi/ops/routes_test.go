package ops

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/domainry/domainry-monitoring-sdk/contract"
	"github.com/domainry/domainry-monitoring-sdk/modulehost"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/selfmonitoring"
)

type stubProvider struct{}

func (stubProvider) Descriptor() contract.OwnerDescriptor {
	return contract.SealOwnerDescriptor(contract.OwnerDescriptor{
		Owner: "monitoring", Module: "praxis-monitoring", Service: "praxis-monitoring", Topology: "saas", FreshnessSeconds: 60,
		CapacityKeys: []string{}, DependencyKeys: []string{}, QueueKeys: []string{}, SLOKeys: []string{}, ControlKeys: []string{},
	})
}

func (p stubProvider) Observe(context.Context) (contract.OwnerObservation, error) {
	return contract.OwnerObservation{
		Descriptor: p.Descriptor(),
		ObservedAt: time.Now().UTC(),
		Status:     contract.OwnerStatusHealthy,
	}.Normalize(), nil
}

type stubHost struct{}

func (stubHost) Identity() contract.Identity {
	return contract.Identity{ServiceName: "praxis-monitoring", ServiceVersion: "0.1.0", DeploymentID: "praxis-monitoring"}
}

func (stubHost) Providers() []modulehost.Provider {
	return []modulehost.Provider{stubProvider{}}
}

func signMetricsToken(t *testing.T, privateKey ed25519.PrivateKey, keyID string, now time.Time) string {
	t.Helper()
	headerJSON, _ := json.Marshal(map[string]any{"alg": "EdDSA", "kid": keyID, "typ": "praxis-service+jwt"})
	payloadJSON, _ := json.Marshal(map[string]any{
		"iss": "https://identity.example.test/runtime", "sub": "service:praxis-prometheus-scraper", "aud": "praxis-monitoring",
		"exp": now.Add(3 * time.Minute).Unix(), "iat": now.Unix(), "nbf": now.Unix(), "jti": "sat_metrics_test",
		"principal_type": "service", "tenant_id": "tenant-a", "application_key": "praxis-prometheus-scraper",
		"workload_key_id": "workload-key-scraper", "authorization_revision": "rev-1",
		"grants": []map[string]string{{"resource": "monitoring.metrics", "action": "read"}},
		"acr":    serviceidentity.WorkloadKeyAssurance, "amr": []string{"workload_key"},
	})
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(payloadJSON)
	sig := ed25519.Sign(privateKey, []byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestMetricsEndpointEmitsOpenMetrics10HistogramTraceExemplars(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyID := "key-metrics-test"
	verifier, err := serviceidentity.NewVerifier("https://identity.example.test/runtime", map[string]ed25519.PublicKey{keyID: publicKey})
	if err != nil {
		t.Fatal(err)
	}

	histogram, err := selfmonitoring.NewExemplarHistogram(
		"praxis_monitoring_http_request_duration_seconds",
		"HTTP request duration in seconds for praxis-monitoring.",
		"seconds",
		[]float64{0.05, 0.25, 1.0},
		16,
	)
	if err != nil {
		t.Fatal(err)
	}
	observedAt := time.Date(2026, time.December, 13, 12, 0, 0, 250000000, time.UTC)
	histogram.Observe(
		[]monitoringdomain.HistogramLabel{
			{Key: "method", Value: "GET"},
			{Key: "route", Value: "overview"},
			{Key: "status_class", Value: "2xx"},
		},
		0.037,
		&monitoringdomain.TraceContext{
			TraceID: "0123456789abcdef0123456789abcdef",
			SpanID:  "fedcba9876543210",
			Sampled: true,
		},
		observedAt,
	)

	routes, err := New(verifier, stubHost{}, histogram)
	if err != nil {
		t.Fatal(err)
	}

	token := signMetricsToken(t, privateKey, keyID, time.Now().UTC())
	req := httptest.NewRequest(http.MethodGet, MetricsPath, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/openmetrics-text; version=1.0.0; charset=utf-8")
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/openmetrics-text; version=1.0.0; charset=utf-8" {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	body := rec.Body.String()
	wantExemplarLine := `praxis_monitoring_http_request_duration_seconds_bucket{method="GET",route="overview",status_class="2xx",le="0.05"} 1 # {trace_id="0123456789abcdef0123456789abcdef",span_id="fedcba9876543210"} 0.037 1797163200.250`
	if !strings.Contains(body, wantExemplarLine+"\n") {
		t.Fatalf("missing OpenMetrics 1.0 exemplar line in /metrics response:\nwant: %s\ngot:\n%s", wantExemplarLine, body)
	}
	if !strings.HasSuffix(body, "# EOF\n") {
		t.Fatalf("OpenMetrics output missing trailing # EOF:\\n%s", body)
	}
	for _, forbidden := range []string{"tenant_id=", "user_id=", "prompt=", "secret="} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("sensitive label %q leaked into /metrics output:\n%s", forbidden, body)
		}
	}
}
