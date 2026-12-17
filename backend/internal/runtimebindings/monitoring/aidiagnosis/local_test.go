package aidiagnosis

import (
	"encoding/json"
	"testing"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

func TestLocalAdvisoryIsBoundToCurrentAlert(t *testing.T) {
	ev := domain.AIDiagnosisEvidence{ContractVersion: domain.AIDiagnosisEvidenceContractVersion, DiagnosisStatus: domain.DiagnosisDegraded, DiagnosisCode: "praxisguardreviewqueuestalled", ReasonCode: "active_alert", Severity: domain.SeverityWarning, OwnerKey: "guard", SignalKind: "owner", SignalKey: "guard", SignalState: "active", Availability: domain.AvailabilityAvailable, Metrics: []domain.DiagnosisEvidenceValue{{Key: "pending_reviews", Value: 9, Unit: "count"}}}
	_, actions := localPlan(ev)
	if len(actions) < 1 {
		t.Fatal("missing runbook")
	}
	output := func(action string) ([]byte, error) {
		raw, _ := json.Marshal(map[string]any{"summary": "复核积压可能延迟消息处理。", "action": action, "confidence": 0.5})
		return localOutput(raw, ev)
	}
	good, err := output(actions[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = domain.ParseStrictAIDiagnosisOutput(good, ev, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"review_queuestalled", "批量放行所有待办。"} {
		if _, err := output(action); err == nil {
			t.Fatal("accepted invalid action")
		}
	}
	ev.Metrics[0].Value = 0
	if _, err := output(actions[0]); err == nil {
		t.Fatal("accepted stale action")
	}
}

func TestReviewQueueDiagnosisMatchesAlert(t *testing.T) {
	direct := domain.AIDiagnosisEvidence{OwnerKey: "guard", SignalKind: "queue", SignalKey: "guard.review_queue", DiagnosisCode: "queue.not_converging", Metrics: []domain.DiagnosisEvidenceValue{{Key: "depth", Value: 9}, {Key: "oldest_age_seconds", Value: 7200}}}
	alert := domain.AIDiagnosisEvidence{DiagnosisCode: "praxisguardreviewqueuestalled", Metrics: []domain.DiagnosisEvidenceValue{{Key: "pending_reviews", Value: 9}, {Key: "oldest_seconds", Value: 7200}}}
	a, steps := localPlan(direct)
	b, expected := localPlan(alert)
	if a != b || len(steps) == 0 || steps[0] != expected[0] {
		t.Fatal("review diagnosis and alert plans differ")
	}
	direct.SignalKey = "guard.classification_queue"
	if other, _ := localPlan(direct); other == a {
		t.Fatal("misclassified the automatic queue")
	}
}
