package prometheuspipeline

import (
	"strings"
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
