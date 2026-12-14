package monitoring

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDiagnosisReportPrefersSpecificDirectEvidence(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	owner := diagnosisCandidateForTest("owner:runtime", "runtime", "runtime", SeverityCritical, "owner", AvailabilityAvailable, now)
	dependency := diagnosisCandidateForTest("dependency:runtime:database", "runtime", "runtime", SeverityCritical, "dependency", AvailabilityAvailable, now)
	alert := ActiveAlert{
		Fingerprint: "0123456789abcdef", AlertName: "RuntimeDependencyUnavailable", Owner: "runtime", Service: "runtime",
		Severity: SeverityCritical, State: AlertStateActive, StartsAt: now.Add(-time.Minute), UpdatedAt: now, EndsAt: now.Add(time.Hour),
	}

	report := BuildDiagnosisReport([]DiagnosisCandidate{owner, dependency}, []ActiveAlert{alert})
	if report.PrimaryCandidate == nil || report.PrimaryCandidate.CandidateID != dependency.CandidateID {
		t.Fatalf("primary candidate = %#v, want %s", report.PrimaryCandidate, dependency.CandidateID)
	}
	if report.Status != DiagnosisCritical {
		t.Fatalf("status = %s, want %s", report.Status, DiagnosisCritical)
	}
	ownerResult := candidateByID(t, report.Candidates, owner.CandidateID)
	if len(ownerResult.Exclusions) != 1 || ownerResult.Exclusions[0].Code != "diagnosis.exclusion.aggregate_superseded" ||
		ownerResult.Exclusions[0].RelatedCandidateID != dependency.CandidateID {
		t.Fatalf("owner exclusions = %#v", ownerResult.Exclusions)
	}
	if len(report.PrimaryCandidate.CorrelativeEvidence) != 1 || report.PrimaryCandidate.Severity != SeverityCritical {
		t.Fatalf("alert correlation changed or disappeared: %#v", report.PrimaryCandidate)
	}
}

func TestDiagnosisReportDoesNotPromoteStaleEvidence(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	stale := diagnosisCandidateForTest("capacity:runtime:stale", "runtime", "runtime", SeverityUnknown, "capacity", AvailabilityStale, now.Add(-time.Hour))
	fresh := diagnosisCandidateForTest("queue:runtime:runs", "runtime", "runtime", SeverityWarning, "queue", AvailabilityAvailable, now)

	report := BuildDiagnosisReport([]DiagnosisCandidate{stale, fresh}, nil)
	if report.PrimaryCandidate == nil || report.PrimaryCandidate.CandidateID != fresh.CandidateID {
		t.Fatalf("primary candidate = %#v, want %s", report.PrimaryCandidate, fresh.CandidateID)
	}
	staleResult := candidateByID(t, report.Candidates, stale.CandidateID)
	if len(staleResult.Exclusions) != 1 || staleResult.Exclusions[0].Code != "diagnosis.exclusion.evidence_not_actionable" ||
		staleResult.Exclusions[0].RelatedCandidateID != fresh.CandidateID {
		t.Fatalf("stale exclusions = %#v", staleResult.Exclusions)
	}
}

func TestDiagnosisReportPreservesEmptyEvidenceArrays(t *testing.T) {
	value := diagnosisCandidateForTest("dependency:runtime:db", "runtime", "runtime", SeverityCritical, "dependency", AvailabilityAvailable, time.Now().UTC())
	value.DirectEvidence[0].Values = nil
	report := BuildDiagnosisReport([]DiagnosisCandidate{value}, nil)
	if report.PrimaryCandidate == nil {
		t.Fatal("missing primary candidate")
	}
	for _, candidate := range []DiagnosisCandidate{report.Candidates[0], *report.PrimaryCandidate} {
		if candidate.CorrelativeEvidence == nil || candidate.Exclusions == nil || candidate.RelatedAlertIDs == nil || candidate.DirectEvidence[0].Values == nil {
			t.Fatal("required evidence arrays would be serialized as null")
		}
	}
}

func TestDiagnosisReportDoesNotCreateCandidateFromAlert(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	alert := ActiveAlert{
		Fingerprint: "0123456789abcdef", AlertName: "RuntimeUnavailable", Owner: "runtime",
		Severity: SeverityCritical, State: AlertStateActive, StartsAt: now.Add(-time.Minute), UpdatedAt: now, EndsAt: now.Add(time.Hour),
	}

	report := BuildDiagnosisReport(nil, []ActiveAlert{alert})
	if report.Status != DiagnosisHealthy || report.PrimaryCandidate != nil || len(report.Candidates) != 0 {
		t.Fatalf("alert created deterministic diagnosis: %#v", report)
	}
}

func TestDiagnosisReportOrderingIsDeterministic(t *testing.T) {
	now := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	values := []DiagnosisCandidate{
		diagnosisCandidateForTest("owner:b", "b", "b", SeverityCritical, "owner", AvailabilityAvailable, now),
		diagnosisCandidateForTest("dependency:a:z", "a", "a", SeverityCritical, "dependency", AvailabilityAvailable, now),
		diagnosisCandidateForTest("dependency:a:a", "a", "a", SeverityCritical, "dependency", AvailabilityAvailable, now),
		diagnosisCandidateForTest("queue:c", "c", "c", SeverityWarning, "queue", AvailabilityAvailable, now),
		diagnosisCandidateForTest("capacity:d", "d", "d", SeverityUnknown, "capacity", AvailabilityUnknown, now),
	}
	want := []string{"dependency:a:a", "dependency:a:z", "owner:b", "queue:c", "capacity:d"}

	first := candidateIDs(BuildDiagnosisReport(values, nil).Candidates)
	for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
		values[left], values[right] = values[right], values[left]
	}
	second := candidateIDs(BuildDiagnosisReport(values, nil).Candidates)
	if !reflect.DeepEqual(first, want) || !reflect.DeepEqual(second, want) {
		t.Fatalf("candidate order first=%v second=%v want=%v", first, second, want)
	}
}

func diagnosisCandidateForTest(id, owner, module string, severity Severity, kind string, availability Availability, observedAt time.Time) DiagnosisCandidate {
	return newDiagnosisCandidate(
		id, owner, module, severity, kind+".state", "diagnosis.cause.owner_unavailable", "diagnosis.impact.operations_unavailable", observedAt,
		DiagnosisEvidence{Kind: kind, Key: kind, State: "unavailable", Availability: availability, Source: "test_source", Unit: "status", ObservedAt: observedAt, Values: []DiagnosisEvidenceValue{}},
		"diagnosis.next.inspect_owner", "diagnosis.next.open_runbook",
	)
}

func candidateByID(t *testing.T, values []DiagnosisCandidate, id string) DiagnosisCandidate {
	t.Helper()
	for _, value := range values {
		if value.CandidateID == id {
			return value
		}
	}
	t.Fatalf("candidate %s not found", id)
	return DiagnosisCandidate{}
}

func candidateIDs(values []DiagnosisCandidate) []string {
	result := make([]string, len(values))
	for index, value := range values {
		result[index] = value.CandidateID
	}
	return result
}

func TestCapacityAndQueueObservationsPreserveTypedFieldsAndOmitUnknowns(t *testing.T) {
	now := time.Date(2026, time.December, 14, 5, 0, 0, 0, time.UTC)
	number := func(v float64) *float64 { return &v }
	capacity := CapacityObservation{
		Key: "runtime.runs", Owner: "runtime", ResourceKind: "active_run",
		Meta: SignalMeta{
			Availability: AvailabilityAvailable, Known: true, ObservedAt: now, Source: "runtime_state", Unit: "runs",
		},
		Current: number(48), ConfiguredLimit: number(64), EffectiveLimit: number(64), Headroom: number(16),
		UtilizationRatio: number(0.75), ArrivalRate: number(3), CompletionRate: number(1), NetGrowthRate: number(2),
		ExhaustionETASeconds: number(8), State: CapacityStateWarning, ThresholdProfile: "runtime_active_run_limit",
	}
	queue := QueueObservation{
		Key: "runtime.fact_outbox", Owner: "runtime",
		Meta: SignalMeta{
			Availability: AvailabilityAvailable, Known: true, ObservedAt: now, Source: "runtime_local_state", Unit: "entries", WindowSeconds: 300,
		},
		Depth: number(12), OldestAgeSeconds: number(45), ArrivalRate: number(2), CompletionRate: number(5),
		DrainETASeconds: number(4), CapacityKey: "runtime.runs", RetryCount: number(3), DeadLetterCount: number(1),
		State: QueueStateGrowing,
	}

	encodedQueue, err := json.Marshal(queue)
	if err != nil {
		t.Fatal(err)
	}
	var decodedQueue QueueObservation
	if err := json.Unmarshal(encodedQueue, &decodedQueue); err != nil {
		t.Fatal(err)
	}
	if decodedQueue.RetryCount == nil || *decodedQueue.RetryCount != 3 || decodedQueue.DeadLetterCount == nil || *decodedQueue.DeadLetterCount != 1 {
		t.Fatalf("queue retry/dead-letter counts not preserved: %+v", decodedQueue)
	}
	if decodedQueue.CapacityKey != "runtime.runs" || decodedQueue.DrainETASeconds == nil || *decodedQueue.DrainETASeconds != 4 {
		t.Fatalf("queue capacity/drain fields not preserved: %+v", decodedQueue)
	}

	unobservedQueue := QueueObservation{
		Key: "secret.lease_queue", Owner: "secret",
		Meta:  SignalMeta{Availability: AvailabilityNotConfigured, Source: "secret_configuration", Unit: "operations"},
		State: QueueStateUnknown,
	}
	encodedUnobserved, err := json.Marshal(unobservedQueue)
	if err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{"depth", "oldest_age_seconds", "arrival_rate", "completion_rate", "drain_eta_seconds", "capacity_key", "retry_count", "dead_letter_count"} {
		if strings.Contains(string(encodedUnobserved), `"`+omitted+`"`) {
			t.Fatalf("unobserved queue fabricated field %q: %s", omitted, encodedUnobserved)
		}
	}

	capEvidence := capacityEvidence(capacity)
	if len(capEvidence.Values) != 5 {
		t.Fatalf("expected 5 capacity evidence values including net_growth_rate and exhaustion_eta_seconds, got %+v", capEvidence.Values)
	}
	qEvidence := queueEvidence(queue)
	if len(qEvidence.Values) != 7 {
		t.Fatalf("expected 7 queue evidence values including retry_count and dead_letter_count, got %+v", qEvidence.Values)
	}
}
