package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/selfmonitoring"
)

func TestRouterRecordsHistogramTraceExemplarsFromValidatedTraceparent(t *testing.T) {
	histogram, err := selfmonitoring.NewHTTPDurationHistogram()
	if err != nil {
		t.Fatalf("new histogram: %v", err)
	}

	var observedContext monitoringdomain.TraceContext
	var hasContext bool
	managementHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observedContext, hasContext = monitoringdomain.TraceContextFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	metricsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if err := histogram.WriteOpenMetrics(&buf); err != nil {
			http.Error(w, "metrics error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/openmetrics-text; version=1.0.0; charset=utf-8")
		_, _ = w.Write(buf.Bytes())
		_, _ = w.Write([]byte("# EOF\n"))
	})

	router, err := NewRouter(RouterDependencies{
		Health:            http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
		Management:        managementHandler,
		BrowserIdentity:   http.NotFoundHandler(),
		FrontendModule:    http.NotFoundHandler(),
		Operations:        metricsHandler,
		DurationHistogram: histogram,
	})
	if err != nil {
		t.Fatalf("new router: %v", err)
	}

	// 1. Sampled valid W3C traceparent -> attaches exemplar.
	sampledReq := httptest.NewRequest(http.MethodGet, "/api/monitoring-management/v1/overview", nil)
	sampledReq.Header.Set("traceparent", "00-0123456789abcdef0123456789abcdef-fedcba9876543210-01")
	sampledRec := httptest.NewRecorder()
	router.ServeHTTP(sampledRec, sampledReq)
	if sampledRec.Code != http.StatusOK || !hasContext || observedContext.TraceID != "0123456789abcdef0123456789abcdef" || observedContext.SpanID != "fedcba9876543210" {
		t.Fatalf("expected validated trace context in request: code=%d has=%v ctx=%+v", sampledRec.Code, hasContext, observedContext)
	}

	// 2. Unsampled traceparent -> does NOT attach exemplar trace_id.
	unsampledReq := httptest.NewRequest(http.MethodGet, "/api/monitoring-management/v1/diagnosis/ai", nil)
	unsampledReq.Header.Set("traceparent", "00-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1111111111111111-00")
	router.ServeHTTP(httptest.NewRecorder(), unsampledReq)

	// 3. Invalid / spoofed traceparent -> ignored safely.
	invalidReq := httptest.NewRequest(http.MethodGet, "/live", nil)
	invalidReq.Header.Set("traceparent", "00-00000000000000000000000000000000-0123456789abcdef-01")
	router.ServeHTTP(httptest.NewRecorder(), invalidReq)

	// Scrape /metrics and verify exact OpenMetrics 1.0 exemplar format.
	metricsRec := httptest.NewRecorder()
	router.ServeHTTP(metricsRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := metricsRec.Body.String()

	exemplarPattern := regexp.MustCompile(`praxis_monitoring_http_request_duration_seconds_bucket\{method="GET",route="overview",status_class="2xx",le="[^"]+"\} 1 # \{trace_id="0123456789abcdef0123456789abcdef",span_id="fedcba9876543210"\} [0-9.eE+-]+ [0-9]+\.[0-9]{3}\n`)
	if !exemplarPattern.MatchString(body) {
		t.Fatalf("expected OpenMetrics 1.0 exemplar on overview histogram bucket, got:\n%s", body)
	}
	if strings.Contains(body, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa") {
		t.Fatalf("unsampled trace_id leaked into histogram exemplar:\n%s", body)
	}
	if strings.Contains(body, "00000000000000000000000000000000") {
		t.Fatalf("all-zero trace_id leaked into histogram exemplar:\n%s", body)
	}
}
