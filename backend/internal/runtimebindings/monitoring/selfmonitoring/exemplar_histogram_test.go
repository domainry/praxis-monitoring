package selfmonitoring

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

func TestExemplarHistogramEmitsOpenMetrics10ExemplarsAndForbidsSensitiveLabels(t *testing.T) {
	histogram, err := NewExemplarHistogram(
		"praxis_monitoring_http_request_duration_seconds",
		"HTTP request duration in seconds.",
		"seconds",
		[]float64{0.05, 0.25, 1.0},
		8,
	)
	if err != nil {
		t.Fatalf("new histogram: %v", err)
	}

	ts := time.Date(2026, time.December, 13, 12, 0, 0, 123000000, time.UTC)
	sampled := &monitoringdomain.TraceContext{
		TraceID: "0123456789abcdef0123456789abcdef",
		SpanID:  "fedcba9876543210",
		Sampled: true,
	}
	unsampled := &monitoringdomain.TraceContext{
		TraceID: "abcdef0123456789abcdef0123456789",
		SpanID:  "0123456789abcdef",
		Sampled: false,
	}

	labels := []monitoringdomain.HistogramLabel{
		{Key: "route", Value: "overview"},
		{Key: "method", Value: "GET"},
		{Key: "status_class", Value: "2xx"},
	}

	if !histogram.Observe(labels, 0.042, sampled, ts) {
		t.Fatal("expected sampled observation to be recorded")
	}
	if !histogram.Observe(labels, 0.12, unsampled, ts.Add(time.Second)) {
		t.Fatal("expected unsampled observation to be recorded")
	}

	for _, forbidden := range []string{"tenant_id", "tenant", "user_id", "user", "prompt", "secret", "token", "authorization"} {
		if histogram.Observe([]monitoringdomain.HistogramLabel{{Key: forbidden, Value: "sensitive"}}, 0.01, sampled, ts) {
			t.Fatalf("forbidden label %q was accepted", forbidden)
		}
	}

	var out bytes.Buffer
	if err := histogram.WriteOpenMetrics(&out); err != nil {
		t.Fatalf("write openmetrics: %v", err)
	}
	text := out.String()

	if !strings.Contains(text, "# TYPE praxis_monitoring_http_request_duration_seconds histogram\n") {
		t.Fatalf("missing histogram TYPE header:\n%s", text)
	}
	if !strings.Contains(text, "# UNIT praxis_monitoring_http_request_duration_seconds seconds\n") {
		t.Fatalf("missing OpenMetrics UNIT header:\n%s", text)
	}

	wantBucketWithExemplar := `praxis_monitoring_http_request_duration_seconds_bucket{method="GET",route="overview",status_class="2xx",le="0.05"} 1 # {trace_id="0123456789abcdef0123456789abcdef",span_id="fedcba9876543210"} 0.042 1797163200.123`
	if !strings.Contains(text, wantBucketWithExemplar+"\n") {
		t.Fatalf("missing expected OpenMetrics exemplar line.\nwant: %s\ngot:\n%s", wantBucketWithExemplar, text)
	}
	wantBucketWithoutExemplar := `praxis_monitoring_http_request_duration_seconds_bucket{method="GET",route="overview",status_class="2xx",le="0.25"} 2`
	if !strings.Contains(text, wantBucketWithoutExemplar+"\n") {
		t.Fatalf("unsampled observation unexpectedly attached exemplar or had wrong cumulative count.\ngot:\n%s", text)
	}
	if strings.Contains(text, unsampled.TraceID) {
		t.Fatalf("unsampled trace_id leaked into metrics:\n%s", text)
	}
	if !strings.Contains(text, `praxis_monitoring_http_request_duration_seconds_bucket{method="GET",route="overview",status_class="2xx",le="+Inf"} 2`+"\n") {
		t.Fatalf("missing +Inf bucket:\n%s", text)
	}
	if !strings.Contains(text, `praxis_monitoring_http_request_duration_seconds_count{method="GET",route="overview",status_class="2xx"} 2`+"\n") {
		t.Fatalf("missing _count:\n%s", text)
	}
}

func TestExemplarHistogramEnforcesSeriesBoundAndRaceSafety(t *testing.T) {
	histogram, err := NewExemplarHistogram(
		"praxis_monitoring_test_duration_seconds",
		"Test duration.",
		"seconds",
		[]float64{0.1, 1.0},
		2,
	)
	if err != nil {
		t.Fatalf("new histogram: %v", err)
	}
	ts := time.Date(2026, time.December, 13, 12, 0, 0, 0, time.UTC)
	trace := &monitoringdomain.TraceContext{TraceID: "0123456789abcdef0123456789abcdef", SpanID: "0123456789abcdef", Sampled: true}

	if !histogram.Observe([]monitoringdomain.HistogramLabel{{Key: "route", Value: "a"}}, 0.05, trace, ts) {
		t.Fatal("series 1 rejected")
	}
	if !histogram.Observe([]monitoringdomain.HistogramLabel{{Key: "route", Value: "b"}}, 0.05, trace, ts) {
		t.Fatal("series 2 rejected")
	}
	if histogram.Observe([]monitoringdomain.HistogramLabel{{Key: "route", Value: "c"}}, 0.05, trace, ts) {
		t.Fatal("series 3 exceeded maxSeries and should have been dropped")
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				histogram.Observe([]monitoringdomain.HistogramLabel{{Key: "route", Value: "a"}}, 0.05+float64(i)*0.01, trace, ts)
				var buf bytes.Buffer
				_ = histogram.WriteOpenMetrics(&buf)
			}
		}(i)
	}
	wg.Wait()
}
