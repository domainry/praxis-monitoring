package monitoring

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type diagnosisLinkCollector struct{ snapshots []domain.TargetSnapshot }

func (collector diagnosisLinkCollector) Collect(context.Context, string) []domain.TargetSnapshot {
	return append([]domain.TargetSnapshot(nil), collector.snapshots...)
}

type diagnosisLinkBuilder struct {
	request domain.ExpertLinkRequest
	calls   int
}

type diagnosisLinkExemplarSource struct {
	exemplar domain.TraceExemplar
	err      error
	request  domain.ExemplarLookupRequest
	calls    int
}

func (source *diagnosisLinkExemplarSource) QueryExemplar(_ context.Context, _ string, request domain.ExemplarLookupRequest) (domain.TraceExemplar, error) {
	source.calls++
	source.request = request
	return source.exemplar, source.err
}

type diagnosisLinkCapabilities struct {
	diagnosisLinkCollector
	*diagnosisLinkBuilder
	*diagnosisLinkExemplarSource
}

func (builder *diagnosisLinkBuilder) Build(_ context.Context, _ string, request domain.ExpertLinkRequest, now time.Time) (domain.ExpertLink, error) {
	builder.calls++
	builder.request = request
	return domain.ExpertLink{Kind: request.Kind, URL: "https://grafana.example/explore", StartsAt: request.StartsAt, EndsAt: request.EndsAt, GeneratedAt: now}, nil
}

func TestDiagnosisExpertLinkRebuildsServerOwnedQuery(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	collector := diagnosisLinkCollector{snapshots: []domain.TargetSnapshot{{
		TargetID: "runtime", CollectedAt: now, FailureCode: "target.unavailable",
	}}}
	builder := &diagnosisLinkBuilder{}
	exemplars := &diagnosisLinkExemplarSource{err: domain.ErrExemplarNotFound}

	value, err := BuildDiagnosisExpertLink(context.Background(), diagnosisLinkCapabilities{collector, builder, exemplars}, "tenant-a", domain.DiagnosisExpertLinkRequest{
		Kind: domain.ExpertLinkLogs, CandidateID: "target:runtime",
	}, now)
	if err != nil {
		t.Fatalf("build diagnosis link: %v", err)
	}
	if value.Kind != domain.ExpertLinkLogs || builder.calls != 1 || builder.request.Service != "runtime" || builder.request.TraceID != "" {
		t.Fatalf("unexpected rebuilt request: value=%#v request=%#v calls=%d", value, builder.request, builder.calls)
	}
	if !builder.request.StartsAt.Equal(now.Add(-15*time.Minute)) || !builder.request.EndsAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("unexpected server-owned time window: %s - %s", builder.request.StartsAt, builder.request.EndsAt)
	}
}

func TestDiagnosisExpertLinkCorrelatesPrometheusExemplarTraceIDIntoGrafanaLink(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	collector := diagnosisLinkCollector{snapshots: []domain.TargetSnapshot{{
		TargetID: "runtime", CollectedAt: now, FailureCode: "target.unavailable",
	}}}
	builder := &diagnosisLinkBuilder{}
	exemplars := &diagnosisLinkExemplarSource{
		exemplar: domain.TraceExemplar{
			TraceID:    "0123456789abcdef0123456789abcdef",
			SpanID:     "fedcba9876543210",
			Value:      0.42,
			ObservedAt: now.Add(-2 * time.Minute),
		},
	}

	_, err := BuildDiagnosisExpertLink(context.Background(), diagnosisLinkCapabilities{collector, builder, exemplars}, "tenant-a", domain.DiagnosisExpertLinkRequest{
		Kind: domain.ExpertLinkTrace, CandidateID: "target:runtime",
	}, now)
	if err != nil {
		t.Fatalf("build diagnosis link with exemplar: %v", err)
	}
	if exemplars.calls != 1 || exemplars.request.Service != "runtime" {
		t.Fatalf("expected server-owned exemplar lookup, got calls=%d req=%+v", exemplars.calls, exemplars.request)
	}
	if builder.request.TraceID != "0123456789abcdef0123456789abcdef" || builder.request.Kind != domain.ExpertLinkTrace {
		t.Fatalf("expected exemplar trace_id to be propagated into Grafana Tempo link, got %+v", builder.request)
	}

	// Invalid exemplar trace ID must be ignored safely, falling back to service-scoped query.
	exemplars.exemplar.TraceID = "00000000000000000000000000000000"
	_, err = BuildDiagnosisExpertLink(context.Background(), diagnosisLinkCapabilities{collector, builder, exemplars}, "tenant-a", domain.DiagnosisExpertLinkRequest{
		Kind: domain.ExpertLinkLogs, CandidateID: "target:runtime",
	}, now)
	if err != nil {
		t.Fatalf("build diagnosis link with invalid exemplar fallback: %v", err)
	}
	if builder.request.TraceID != "" {
		t.Fatalf("invalid exemplar trace_id leaked into Grafana link: %q", builder.request.TraceID)
	}
}

func TestDiagnosisExpertLinkRejectsCandidateNotInCurrentEvidence(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	builder := &diagnosisLinkBuilder{}
	exemplars := &diagnosisLinkExemplarSource{err: domain.ErrExemplarNotFound}
	_, err := BuildDiagnosisExpertLink(context.Background(), diagnosisLinkCapabilities{diagnosisLinkCollector{}, builder, exemplars}, "tenant-a", domain.DiagnosisExpertLinkRequest{
		Kind: domain.ExpertLinkTrace, CandidateID: "target:runtime",
	}, now)
	if !errors.Is(err, domain.ErrInvalidExpertLink) || builder.calls != 0 || exemplars.calls != 0 {
		t.Fatalf("missing candidate result: err=%v calls=%d exemplarCalls=%d", err, builder.calls, exemplars.calls)
	}
}
