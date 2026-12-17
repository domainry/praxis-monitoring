package monitoring

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTracesCrossTenantIsolationForgedLabelsSecretScrubAndRoundTrip(t *testing.T) {
	t.Setenv("PRAXIS_MONITORING_DEVELOPMENT", "false")

	traceTenantA := "11111111111111111111111111111111"
	traceTenantB := "22222222222222222222222222222222"
	traceUntagged := "33333333333333333333333333333333"

	var tempoOrgHeaders []string
	var lokiOrgHeaders []string

	tempo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tempoOrgHeaders = append(tempoOrgHeaders, r.Header.Get("X-Scope-OrgID"))
		switch r.URL.Path {
		case "/api/traces/" + traceTenantA:
			_, _ = w.Write([]byte(`{"batches":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"praxis-control"}},{"key":"praxis.tenant_id","value":{"stringValue":"tenant-a"}}]},"scopeSpans":[{"spans":[{"spanId":"aaaa1111aaaa1111","name":"POST /commands","kind":2,"startTimeUnixNano":"1797500000000000000","endTimeUnixNano":"1797500000500000000","status":{"code":2,"message":"db_timeout"},"attributes":[{"key":"request.id","value":{"stringValue":"req-shared-001"}},{"key":"http.response.status_code","value":{"stringValue":"500"}}]}]}]}]}`))
		case "/api/traces/" + traceTenantB:
			_, _ = w.Write([]byte(`{"batches":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"praxis-control"}},{"key":"praxis.tenant_id","value":{"stringValue":"tenant-b"}}]},"scopeSpans":[{"spans":[{"spanId":"bbbb2222bbbb2222","name":"POST /commands","kind":2,"startTimeUnixNano":"1797500000000000000","endTimeUnixNano":"1797500000500000000","status":{"code":0},"attributes":[{"key":"request.id","value":{"stringValue":"req-shared-001"}}]}]}]}]}`))
		case "/api/traces/" + traceUntagged:
			_, _ = w.Write([]byte(`{"batches":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"praxis-control"}}]},"scopeSpans":[{"spans":[{"spanId":"cccc3333cccc3333","name":"GET /health","kind":2,"startTimeUnixNano":"1797500000000000000","endTimeUnixNano":"1797500000100000000","status":{"code":0}}]}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tempo.Close()

	loki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lokiOrgHeaders = append(lokiOrgHeaders, r.Header.Get("X-Scope-OrgID"))
		resp := map[string]any{
			"data": map[string]any{
				"result": []map[string]any{
					{
						"stream": map[string]string{"service_name": "praxis-control", "level": "ERROR", "tenant_id": "tenant-a"},
						"values": [][]string{
							{"1797500000250000000", `{"tenant_id":"tenant-a","trace_id":"11111111111111111111111111111111","level":"ERROR","msg":"db error Authorization: Bearer SECRET_JWT_123 dsn=postgres://admin:superpass@db:5432/praxis key=sk-live-secret999"}`},
						},
					},
					{
						"stream": map[string]string{"service_name": "praxis-control", "level": "INFO", "tenant_id": "tenant-b"},
						"values": [][]string{
							{"1797500000260000000", `{"tenant_id":"tenant-b","trace_id":"11111111111111111111111111111111","msg":"TENANT_B_PRIVATE_LOG"}`},
						},
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer loki.Close()

	t.Setenv("PRAXIS_MONITORING_TEMPO_URL", tempo.URL)
	t.Setenv("PRAXIS_MONITORING_LOKI_URL", loki.URL)

	ctx := context.Background()

	// 1. Tenant A cannot read Tenant B's trace (same request_id)
	_, status, code := handleTracesDetail(ctx, "tenant-a", "trace_id="+traceTenantB)
	if status != http.StatusNotFound || code != "trace_not_found" {
		t.Fatalf("cross-tenant trace read must return 404, got %d %q", status, code)
	}

	// 2. Forged tenant_id or raw tags query parameters rejected
	_, status, code = handleTracesSearch(ctx, "tenant-a", "tenant_id=tenant-b&limit=10")
	if status != http.StatusForbidden || code != "tenant_mismatch" {
		t.Fatalf("forged tenant_id must return 403, got %d %q", status, code)
	}
	_, status, code = handleTracesSearch(ctx, "tenant-a", "tags=praxis.tenant_id=tenant-b")
	if status != http.StatusBadRequest || code != "forged_tags_forbidden" {
		t.Fatalf("forged tags must return 400, got %d %q", status, code)
	}

	// 3. Untagged trace rejected in non-dev multi-tenant mode
	_, status, _ = handleTracesDetail(ctx, "tenant-a", "trace_id="+traceUntagged)
	if status != http.StatusNotFound {
		t.Fatalf("untagged trace must be blocked in enterprise mode, got %d", status)
	}

	// 4. Time window > 24h rejected
	nowMs := time.Now().UnixMilli()
	fromMs := nowMs - (48 * time.Hour).Milliseconds()
	_, status, code = handleTracesSearch(ctx, "tenant-a", "from_ms="+formatInt64(fromMs)+"&to_ms="+formatInt64(nowMs))
	if status != http.StatusBadRequest || code != "time_window_exceeded" {
		t.Fatalf("window > 24h must return 400 time_window_exceeded, got %d %q", status, code)
	}

	// 5. Tenant A reads own error trace, sees correlated error log with trace_id round-trip,
	//    ZERO Tenant B logs, and ZERO secret hits
	detail, status, code := handleTracesDetail(ctx, "tenant-a", "trace_id="+traceTenantA)
	if status != http.StatusOK || code != "" {
		t.Fatalf("expected 200 for tenant-a own trace, got %d %q", status, code)
	}
	if detail.ErrorCount != 1 || len(detail.Logs) != 1 {
		t.Fatalf("expected 1 error span and 1 tenant-a log, got errors=%d logs=%d", detail.ErrorCount, len(detail.Logs))
	}
	logLine := detail.Logs[0].Line
	if !strings.Contains(logLine, traceTenantA) {
		t.Fatalf("expected correlated log to contain trace_id for round-trip, got %s", logLine)
	}
	for _, forbidden := range []string{"SECRET_JWT_123", "superpass", "sk-live-secret999", "TENANT_B_PRIVATE_LOG"} {
		if strings.Contains(logLine, forbidden) {
			t.Fatalf("secret or cross-tenant data leaked into log: %s", forbidden)
		}
	}

	// 6. Verify native multi-tenant X-Scope-OrgID header was sent on Tempo & Loki requests
	if len(tempoOrgHeaders) == 0 || tempoOrgHeaders[len(tempoOrgHeaders)-1] != "tenant-a" {
		t.Fatalf("expected X-Scope-OrgID=tenant-a on Tempo requests, got %v", tempoOrgHeaders)
	}
	if len(lokiOrgHeaders) == 0 || lokiOrgHeaders[len(lokiOrgHeaders)-1] != "tenant-a" {
		t.Fatalf("expected X-Scope-OrgID=tenant-a on Loki requests, got %v", lokiOrgHeaders)
	}
}

func formatInt64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLogLineAuthorizedForTenant_StrictIsolation(t *testing.T) {
	traceID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	// Prefix-similar tenant must NOT match (tenant-alpha vs tenant-alpha-2)
	prefixLine := `{"tenant_id":"tenant-alpha-2","trace_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","level":"ERROR","event":"runtime.start.failed"}`
	if logLineAuthorizedForTenant(prefixLine, "", "tenant-alpha", traceID, false) {
		t.Fatal("prefix-similar tenant-alpha-2 must not be authorized for tenant-alpha")
	}

	// Missing tenant_id must fail closed in production mode
	missingTenantLine := `{"trace_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","level":"ERROR","event":"runtime.start.failed"}`
	if logLineAuthorizedForTenant(missingTenantLine, "", "tenant-alpha", traceID, false) {
		t.Fatal("log line missing tenant_id must be rejected in production mode")
	}

	// Non-JSON raw text containing trace_id must fail closed in production mode
	if logLineAuthorizedForTenant("raw text "+traceID+" tenant-alpha", "", "tenant-alpha", traceID, false) {
		t.Fatal("non-JSON line must be rejected in production mode")
	}

	// Different trace_id must be rejected even if tenant matches
	wrongTraceLine := `{"tenant_id":"tenant-alpha","trace_id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","level":"ERROR"}`
	if logLineAuthorizedForTenant(wrongTraceLine, "", "tenant-alpha", traceID, false) {
		t.Fatal("mismatched trace_id must be rejected")
	}

	// Exact tenant_id and trace_id match is allowed
	exactLine := `{"tenant_id":"tenant-alpha","trace_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","level":"ERROR","event":"runtime.start.failed"}`
	if !logLineAuthorizedForTenant(exactLine, "", "tenant-alpha", traceID, false) {
		t.Fatal("exact tenant_id + trace_id match should be authorized")
	}
}
