package prometheuspipeline

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

// Only server-owned expressions and numeric results may reach the advisory.
func alertQueries(name, owner string) map[string]string {
	switch name {
	case "PraxisNodeCapacityCritical":
		return map[string]string{"disk_free_bytes": `min(domainry_owner_capacity_headroom{owner="node",key="disk"})`, "disk_used_ratio": `max(domainry_owner_capacity_utilization_ratio{owner="node",key="disk"})`, "cpu_reserved_ratio": `max(domainry_owner_capacity_utilization_ratio{owner="node",key="cpu_reservation"})`, "memory_reserved_ratio": `max(domainry_owner_capacity_utilization_ratio{owner="node",key="memory_reservation"})`}
	case "PraxisControlCommandQueueStalled":
		return map[string]string{"creation_queue": `sum(domainry_owner_queue_depth{owner="control",key="runtime_provision_commands"})`, "stop_queue": `sum(domainry_owner_queue_depth{owner="control",key="runtime_stop_commands"})`, "removal_queue": `sum(domainry_owner_queue_depth{owner="control",key="runtime_remove_commands"})`}
	case "PraxisGuardReviewQueueStalled":
		return map[string]string{"oldest_seconds": `max(domainry_owner_queue_oldest_age_seconds{owner="guard",key="review_queue"})`, "pending_reviews": `sum(domainry_owner_queue_depth{owner="guard",key="review_queue"})`}
	case "PraxisMonitoringPrometheusRuleIterationsMissed", "PraxisMonitoringPrometheusRuleEvaluationFailing":
		return map[string]string{"missed_5m": `sum(increase(prometheus_rule_group_iterations_missed_total{job="prometheus"}[5m]))`, "errors_5m": `sum(increase(prometheus_rule_evaluation_failures_total{job="prometheus"}[5m]))`, "max_duration_seconds": `max(max_over_time(prometheus_rule_group_last_duration_seconds{job="prometheus"}[5m]))`, "interval_seconds": `min(prometheus_rule_group_interval_seconds{job="prometheus"})`}
	}
	switch owner {
	case "console", "secret", "llm_gateway", "identity", "runtime", "guard", "usage", "control", "node", "relay":
		filter := `{owner="` + owner + `"}`
		samples := "sum(domainry_owner_slo_total" + filter + ")"
		if owner == "identity" && strings.HasSuffix(name, "EvidenceUnknown") {
			samples = `sum(domainry_owner_slo_total{owner="identity",key="sso_authentication_requests"})`
		}
		if owner == "llm_gateway" && strings.HasSuffix(name, "EvidenceUnknown") {
			samples = `sum(domainry_owner_slo_total{owner="llm_gateway",key="model_call"})`
		}
		return map[string]string{"unavailable_instances": "count(domainry_owner_status" + filter + " == 2) or (0 * count(domainry_owner_status" + filter + "))", "observed_instances": "count(domainry_owner_status" + filter + ")", "slo_samples": samples}
	}
	return nil
}

func (c *Client) AlertMetrics(ctx context.Context, tenant string, alert domain.ActiveAlert) []domain.DiagnosisEvidenceValue {
	out := []domain.DiagnosisEvidenceValue{}
	if c == nil {
		return out
	}
	profile, ok := c.profiles[tenant]
	if !ok {
		return out
	}
	queries := alertQueries(alert.AlertName, alert.Owner)
	if len(queries) == 0 {
		return out
	}
	var parts []string
	for k, expr := range queries {
		parts = append(parts, `label_replace((`+expr+`),"signal","`+k+`","","")`)
	}
	sort.Strings(parts)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	payload, err := c.query(ctx, tenant, profile, "/api/v1/query", url.Values{"query": {strings.Join(parts, " or ")}, "timeout": {"2s"}, "limit": {"8"}})
	if err != nil {
		return out
	}
	defer clear(payload)
	var response struct {
		Status string
		Data   struct {
			ResultType string
			Result     []struct {
				Metric map[string]string
				Value  []json.RawMessage
			}
		}
	}
	if json.Unmarshal(payload, &response) != nil || response.Status != "success" || response.Data.ResultType != "vector" {
		return out
	}
	for _, row := range response.Data.Result {
		k := row.Metric["signal"]
		var raw string
		if queries[k] == "" || len(row.Value) != 2 || json.Unmarshal(row.Value[1], &raw) != nil {
			continue
		}
		delete(queries, k)
		v, err := strconv.ParseFloat(raw, 64)
		unit := "count"
		for _, u := range []string{"bytes", "seconds", "ratio"} {
			if strings.HasSuffix(k, "_"+u) {
				unit = u
			}
		}
		m := domain.DiagnosisEvidenceValue{Key: k, Value: v, Unit: unit}
		if err == nil && m.HasValidNumericEvidence() {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
