package grafanalinks

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

func writeRegistryFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "grafana.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write grafana registry: %v", err)
	}
	return path
}

func TestBuilderEnforcesTenantIsolationAndSafeTemplates(t *testing.T) {
	registry := writeRegistryFile(t, `{
		"maximum_window_seconds": 3600,
		"tenants": [
			{
				"tenant_id": "tenant-a",
				"public_base_url": "https://grafana.example.com/ops",
				"organization_id": 12,
				"tempo_datasource_uid": "tempo_a",
				"loki_datasource_uid": "loki_a"
			}
		]
	}`)
	builder, err := Open(Config{Development: false, RegistryFile: registry})
	if err != nil {
		t.Fatalf("open builder: %v", err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	req := domain.ExpertLinkRequest{
		Kind:     domain.ExpertLinkLogs,
		TraceID:  "0123456789abcdef0123456789abcdef",
		Service:  "praxis-control",
		StartsAt: now.Add(-15 * time.Minute),
		EndsAt:   now,
	}
	link, err := builder.Build(context.Background(), "tenant-a", req, now)
	if err != nil {
		t.Fatalf("build logs link: %v", err)
	}
	parsed, err := url.Parse(link.URL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if parsed.Scheme != "https" || parsed.Host != "grafana.example.com" || parsed.Path != "/ops/explore" {
		t.Fatalf("unexpected url base: %s", link.URL)
	}
	if parsed.Query().Get("orgId") != "12" {
		t.Fatalf("expected orgId=12, got %q", parsed.Query().Get("orgId"))
	}
	var panes map[string]pane
	if err := json.Unmarshal([]byte(parsed.Query().Get("panes")), &panes); err != nil {
		t.Fatalf("decode panes: %v", err)
	}
	p := panes["monitoring"]
	if p.Datasource != "loki_a" || len(p.Queries) != 1 || p.Queries[0].Datasource.UID != "loki_a" {
		t.Fatalf("unexpected loki pane: %+v", p)
	}
	expectedExpr := `{service_name="praxis-control"} | json | trace_id="0123456789abcdef0123456789abcdef"`
	if p.Queries[0].Expression != expectedExpr {
		t.Fatalf("unexpected loki expression: %q", p.Queries[0].Expression)
	}

	traceReq := req
	traceReq.Kind = domain.ExpertLinkTrace
	traceReq.TraceID = ""
	traceLink, err := builder.Build(context.Background(), "tenant-a", traceReq, now)
	if err != nil {
		t.Fatalf("build trace link: %v", err)
	}
	traceParsed, err := url.Parse(traceLink.URL)
	if err != nil {
		t.Fatalf("parse trace url: %v", err)
	}
	var tracePanes map[string]pane
	if err := json.Unmarshal([]byte(traceParsed.Query().Get("panes")), &tracePanes); err != nil {
		t.Fatalf("decode trace panes: %v", err)
	}
	if tracePanes["monitoring"].Datasource != "tempo_a" || tracePanes["monitoring"].Queries[0].Query != `{ resource.service.name = "praxis-control" }` {
		t.Fatalf("unexpected trace pane: %+v", tracePanes["monitoring"])
	}

	exemplarTraceReq := req
	exemplarTraceReq.Kind = domain.ExpertLinkTrace
	exemplarTraceLink, err := builder.Build(context.Background(), "tenant-a", exemplarTraceReq, now)
	if err != nil {
		t.Fatalf("build exemplar trace link: %v", err)
	}
	exemplarTraceParsed, err := url.Parse(exemplarTraceLink.URL)
	if err != nil {
		t.Fatalf("parse exemplar trace url: %v", err)
	}
	var exemplarTracePanes map[string]pane
	if err := json.Unmarshal([]byte(exemplarTraceParsed.Query().Get("panes")), &exemplarTracePanes); err != nil {
		t.Fatalf("decode exemplar trace panes: %v", err)
	}
	if exemplarTracePanes["monitoring"].Datasource != "tempo_a" || exemplarTracePanes["monitoring"].Queries[0].Query != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected exemplar Tempo pane: %+v", exemplarTracePanes["monitoring"])
	}

	if _, err := builder.Build(context.Background(), "tenant-b", req, now); !errors.Is(err, domain.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured for unconfigured tenant, got %v", err)
	}

	oversizedWindow := req
	oversizedWindow.StartsAt = now.Add(-2 * time.Hour)
	if _, err := builder.Build(context.Background(), "tenant-a", oversizedWindow, now); !errors.Is(err, domain.ErrInvalidExpertLink) {
		t.Fatalf("expected ErrInvalidExpertLink for window exceeding max, got %v", err)
	}

	injectedService := req
	injectedService.Service = `praxis-control"} | logfmt`
	if _, err := builder.Build(context.Background(), "tenant-a", injectedService, now); !errors.Is(err, domain.ErrInvalidExpertLink) {
		t.Fatalf("expected ErrInvalidExpertLink for injected service, got %v", err)
	}

	oversizedService := req
	oversizedService.Service = strings.Repeat("a", 192)
	if _, err := builder.Build(context.Background(), "tenant-a", oversizedService, now); !errors.Is(err, domain.ErrInvalidExpertLink) {
		t.Fatalf("expected ErrInvalidExpertLink for oversized service, got %v", err)
	}
}

func TestOpenRejectsUnsafeGrafanaURLsAndDuplicateTenants(t *testing.T) {
	cases := []struct {
		name        string
		development bool
		doc         string
	}{
		{
			name:        "http rejected in production",
			development: false,
			doc:         `{"maximum_window_seconds":3600,"tenants":[{"tenant_id":"tenant-a","public_base_url":"http://127.0.0.1:3000","organization_id":1,"tempo_datasource_uid":"t1","loki_datasource_uid":"l1"}]}`,
		},
		{
			name:        "http non-loopback rejected in development",
			development: true,
			doc:         `{"maximum_window_seconds":3600,"tenants":[{"tenant_id":"tenant-a","public_base_url":"http://grafana.example.com","organization_id":1,"tempo_datasource_uid":"t1","loki_datasource_uid":"l1"}]}`,
		},
		{
			name:        "userinfo rejected",
			development: true,
			doc:         `{"maximum_window_seconds":3600,"tenants":[{"tenant_id":"tenant-a","public_base_url":"https://user:pass@grafana.example.com","organization_id":1,"tempo_datasource_uid":"t1","loki_datasource_uid":"l1"}]}`,
		},
		{
			name:        "duplicate tenant rejected",
			development: true,
			doc:         `{"maximum_window_seconds":3600,"tenants":[{"tenant_id":"tenant-a","public_base_url":"https://grafana.example.com","organization_id":1,"tempo_datasource_uid":"t1","loki_datasource_uid":"l1"},{"tenant_id":"tenant-a","public_base_url":"https://grafana.example.com","organization_id":2,"tempo_datasource_uid":"t2","loki_datasource_uid":"l2"}]}`,
		},
		{
			name:        "unknown field rejected",
			development: true,
			doc:         `{"maximum_window_seconds":3600,"extra":true,"tenants":[{"tenant_id":"tenant-a","public_base_url":"https://grafana.example.com","organization_id":1,"tempo_datasource_uid":"t1","loki_datasource_uid":"l1"}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeRegistryFile(t, tc.doc)
			if _, err := Open(Config{Development: tc.development, RegistryFile: path}); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
