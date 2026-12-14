package monitoring

import (
	"errors"
	"sort"
	"time"
)

var ErrUnavailable = errors.New("monitoring evidence is unavailable")

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityWarning  Severity = "warning"
	SeverityInfo     Severity = "info"
	SeverityUnknown  Severity = "unknown"
)

type DiagnosisStatus string

const (
	DiagnosisHealthy    DiagnosisStatus = "healthy"
	DiagnosisDegraded   DiagnosisStatus = "degraded"
	DiagnosisCritical   DiagnosisStatus = "critical"
	DiagnosisIncomplete DiagnosisStatus = "incomplete"
)

type DiagnosisConfidence string

const (
	DiagnosisConfidenceHigh    DiagnosisConfidence = "high"
	DiagnosisConfidenceMedium  DiagnosisConfidence = "medium"
	DiagnosisConfidenceUnknown DiagnosisConfidence = "unknown"
)

type EvaluationScope struct {
	TenantID string
	At       time.Time
}

func (scope EvaluationScope) IsValid() bool {
	return scope.TenantID != "" && !scope.At.IsZero()
}

type DiagnosisReport struct {
	Status           DiagnosisStatus      `json:"status"`
	PrimaryCandidate *DiagnosisCandidate  `json:"primary_candidate,omitempty"`
	Candidates       []DiagnosisCandidate `json:"candidates"`
}

type DiagnosisCandidate struct {
	CandidateID         string                         `json:"candidate_id"`
	Component           string                         `json:"component"`
	Module              string                         `json:"module"`
	Owner               string                         `json:"owner"`
	Severity            Severity                       `json:"severity"`
	Confidence          DiagnosisConfidence            `json:"confidence"`
	Code                string                         `json:"code"`
	ReasonCode          string                         `json:"reason_code"`
	DirectEvidence      []DiagnosisEvidence            `json:"direct_evidence"`
	CorrelativeEvidence []DiagnosisCorrelativeEvidence `json:"correlative_evidence"`
	Exclusions          []DiagnosisExclusion           `json:"exclusions"`
	BusinessImpactCode  string                         `json:"business_impact_code"`
	ImmediateActionCode string                         `json:"immediate_action_code"`
	LongTermActionCode  string                         `json:"long_term_action_code"`
	ThresholdProfile    string                         `json:"threshold_profile,omitempty"`
	RelatedAlertIDs     []string                       `json:"related_alerts"`
	TraceQuery          *DiagnosisQuery                `json:"trace_query,omitempty"`
	LogQuery            *DiagnosisQuery                `json:"log_query,omitempty"`
	ObservedAt          time.Time                      `json:"observed_at"`
}

type DiagnosisCorrelativeEvidence struct {
	AlertFingerprint string    `json:"alert_fingerprint"`
	AlertName        string    `json:"alert_name"`
	Owner            string    `json:"owner"`
	Service          string    `json:"service,omitempty"`
	Severity         Severity  `json:"severity"`
	ObservedAt       time.Time `json:"observed_at"`
}

type DiagnosisExclusion struct {
	Code               string `json:"code"`
	RelatedCandidateID string `json:"related_candidate_id,omitempty"`
}

type DiagnosisQuery struct {
	Owner    string    `json:"owner"`
	Service  string    `json:"service"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type DiagnosisEvidence struct {
	Kind         string                   `json:"kind"`
	Key          string                   `json:"key"`
	State        string                   `json:"state"`
	Availability Availability             `json:"availability"`
	Source       string                   `json:"source"`
	Unit         string                   `json:"unit"`
	ObservedAt   time.Time                `json:"observed_at,omitzero"`
	Values       []DiagnosisEvidenceValue `json:"values"`
}

type DiagnosisEvidenceValue struct {
	Key   string  `json:"key"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

type TargetSnapshot struct {
	TargetID    string
	CollectedAt time.Time
	Envelope    ObservationEnvelope
	FailureCode string
}

func DiagnoseCandidates(snapshot TargetSnapshot) []DiagnosisCandidate {
	snapshot = ApplyFreshness(snapshot)
	if snapshot.FailureCode != "" {
		result := newDiagnosisCandidate(
			"target:"+snapshot.TargetID, "monitoring", snapshot.TargetID, SeverityUnknown, snapshot.FailureCode,
			"diagnosis.cause.evidence_unavailable", "diagnosis.impact.visibility_unknown", snapshot.CollectedAt,
			DiagnosisEvidence{Kind: "target", Key: snapshot.TargetID, State: "unknown", Availability: AvailabilityUnknown, Source: "target_collection", Unit: "status", Values: []DiagnosisEvidenceValue{}},
			"diagnosis.next.verify_target", "diagnosis.next.refresh_evidence",
		)
		return []DiagnosisCandidate{result}
	}
	result := make([]DiagnosisCandidate, 0)
	collectionErrors := make(map[string][]string, len(snapshot.Envelope.Errors))
	for _, problem := range snapshot.Envelope.Errors {
		collectionErrors[problem.Owner] = append(collectionErrors[problem.Owner], problem.Code)
	}
	for _, owner := range snapshot.Envelope.Owners {
		ownerKey, service := owner.Descriptor.Owner, owner.Descriptor.Service
		if codes := collectionErrors[ownerKey]; len(codes) > 0 {
			for _, code := range codes {
				result = append(result, newDiagnosisCandidate(
					"collection:"+snapshot.TargetID+":"+ownerKey+":"+code, ownerKey, service, SeverityUnknown, code,
					"diagnosis.cause.collection_failed", "diagnosis.impact.visibility_unknown", owner.ObservedAt,
					DiagnosisEvidence{Kind: "collection", Key: ownerKey, State: "unknown", Availability: AvailabilityUnknown, Source: "owner_snapshot", Unit: "status", ObservedAt: owner.ObservedAt, Values: []DiagnosisEvidenceValue{}},
					"diagnosis.next.inspect_owner", "diagnosis.next.refresh_evidence",
				))
			}
			continue
		}
		if ownerIsStale(snapshot.CollectedAt, owner) {
			result = append(result, newDiagnosisCandidate(
				"owner:"+snapshot.TargetID+":"+ownerKey+":stale", ownerKey, service, SeverityUnknown, "owner.stale",
				"diagnosis.cause.evidence_stale", "diagnosis.impact.visibility_unknown", owner.ObservedAt,
				ownerEvidence(owner, AvailabilityStale, "stale"),
				"diagnosis.next.refresh_evidence", "diagnosis.next.inspect_owner",
			))
			continue
		}
		switch owner.Status {
		case OwnerStatusUnavailable:
			result = append(result, newDiagnosisCandidate(
				"owner:"+snapshot.TargetID+":"+ownerKey, ownerKey, service, SeverityCritical, "owner.unavailable",
				"diagnosis.cause.owner_unavailable", "diagnosis.impact.operations_unavailable", owner.ObservedAt,
				ownerEvidence(owner, AvailabilityAvailable, "unavailable"),
				"diagnosis.next.inspect_owner", "diagnosis.next.open_runbook",
			))
		case OwnerStatusDegraded:
			result = append(result, newDiagnosisCandidate(
				"owner:"+snapshot.TargetID+":"+ownerKey, ownerKey, service, SeverityWarning, "owner.degraded",
				"diagnosis.cause.owner_degraded", "diagnosis.impact.performance_degraded", owner.ObservedAt,
				ownerEvidence(owner, AvailabilityAvailable, "degraded"),
				"diagnosis.next.inspect_owner", "diagnosis.next.open_runbook",
			))
		case OwnerStatusUnknown:
			result = append(result, newDiagnosisCandidate(
				"owner:"+snapshot.TargetID+":"+ownerKey, ownerKey, service, SeverityUnknown, "owner.unknown",
				"diagnosis.cause.owner_unknown", "diagnosis.impact.visibility_unknown", owner.ObservedAt,
				ownerEvidence(owner, AvailabilityUnknown, "unknown"),
				"diagnosis.next.inspect_owner", "diagnosis.next.refresh_evidence",
			))
		}
		for _, capacity := range owner.Capacities {
			severity, code, cause, impact, next := capacityDiagnosis(capacity)
			if code == "" {
				continue
			}
			candidate := newDiagnosisCandidate(
				"capacity:"+snapshot.TargetID+":"+ownerKey+":"+capacity.Key, ownerKey, service, severity, code, cause, impact, diagnosisObservedAt(capacity.Meta, owner.ObservedAt),
				capacityEvidence(capacity), next...,
			)
			candidate.ThresholdProfile = capacity.ThresholdProfile
			result = append(result, candidate)
		}
		for _, queue := range owner.Queues {
			severity, code, cause, next := queueDiagnosis(queue)
			if code == "" {
				continue
			}
			result = append(result, newDiagnosisCandidate(
				"queue:"+snapshot.TargetID+":"+ownerKey+":"+queue.Key, ownerKey, service, severity, code, cause,
				"diagnosis.impact.work_delayed", diagnosisObservedAt(queue.Meta, owner.ObservedAt), queueEvidence(queue), next...,
			))
		}
		for _, dependency := range owner.Dependencies {
			severity, code, cause, next := dependencyDiagnosis(dependency)
			if code == "" {
				continue
			}
			result = append(result, newDiagnosisCandidate(
				"dependency:"+snapshot.TargetID+":"+ownerKey+":"+dependency.Key, ownerKey, service, severity, code, cause,
				"diagnosis.impact.dependency_failure", diagnosisObservedAt(dependency.Meta, owner.ObservedAt), dependencyEvidence(dependency), next...,
			))
		}
		for _, slo := range owner.SLOInputs {
			severity, code, cause, next := sloDiagnosis(slo)
			if code == "" {
				continue
			}
			result = append(result, newDiagnosisCandidate(
				"slo:"+snapshot.TargetID+":"+ownerKey+":"+slo.Key, ownerKey, service, severity, code, cause,
				"diagnosis.impact.service_level_risk", diagnosisObservedAt(slo.Meta, owner.ObservedAt), sloEvidence(slo), next...,
			))
		}
	}
	sort.Slice(result, func(left, right int) bool {
		leftRank, rightRank := severityRank(result[left].Severity), severityRank(result[right].Severity)
		if leftRank != rightRank {
			return leftRank > rightRank
		}
		return result[left].CandidateID < result[right].CandidateID
	})
	return result
}

func BuildDiagnosisReport(candidates []DiagnosisCandidate, alerts []ActiveAlert) DiagnosisReport {
	result := DiagnosisReport{Status: DiagnosisHealthy, Candidates: cloneDiagnosisCandidates(candidates)}
	correlateDiagnosisAlerts(result.Candidates, alerts)
	sort.Slice(result.Candidates, func(left, right int) bool {
		return diagnosisCandidateLess(result.Candidates[left], result.Candidates[right])
	})

	primaryID := ""
	for index := range result.Candidates {
		candidate := &result.Candidates[index]
		if !candidate.IsActionable() {
			candidate.Exclusions = append(candidate.Exclusions, DiagnosisExclusion{Code: "diagnosis.exclusion.evidence_not_actionable"})
			continue
		}
		if candidate.IsAggregate() {
			if specific := strongestSpecificCandidate(result.Candidates, *candidate); specific != nil {
				candidate.Exclusions = append(candidate.Exclusions, DiagnosisExclusion{
					Code: "diagnosis.exclusion.aggregate_superseded", RelatedCandidateID: specific.CandidateID,
				})
			}
		}
	}
	for index := range result.Candidates {
		candidate := &result.Candidates[index]
		if candidate.IsActionable() && len(candidate.Exclusions) == 0 {
			primaryID = candidate.CandidateID
			break
		}
	}
	if primaryID == "" {
		if len(result.Candidates) > 0 {
			result.Status = DiagnosisIncomplete
		}
		return result
	}
	for index := range result.Candidates {
		candidate := &result.Candidates[index]
		if !candidate.IsActionable() && len(candidate.Exclusions) > 0 {
			candidate.Exclusions[0].RelatedCandidateID = primaryID
		}
		if candidate.CandidateID == primaryID {
			primary := cloneDiagnosisCandidate(*candidate)
			result.PrimaryCandidate = &primary
		}
	}
	result.Status = DiagnosisDegraded
	for _, candidate := range result.Candidates {
		if candidate.IsUnexcludedCritical() {
			result.Status = DiagnosisCritical
			break
		}
	}
	return result
}

func ApplyFreshness(snapshot TargetSnapshot) TargetSnapshot {
	if snapshot.FailureCode != "" || snapshot.CollectedAt.IsZero() {
		return snapshot
	}
	for ownerIndex := range snapshot.Envelope.Owners {
		owner := &snapshot.Envelope.Owners[ownerIndex]
		if !ownerIsStale(snapshot.CollectedAt, *owner) {
			continue
		}
		owner.Status = OwnerStatusUnknown
		for index := range owner.Capacities {
			markStale(&owner.Capacities[index].Meta)
		}
		for index := range owner.Queues {
			markStale(&owner.Queues[index].Meta)
		}
		for index := range owner.Dependencies {
			markStale(&owner.Dependencies[index].Meta)
		}
		for index := range owner.SLOInputs {
			markStale(&owner.SLOInputs[index].Meta)
		}
	}
	return snapshot
}

func ownerIsStale(collectedAt time.Time, owner OwnerObservation) bool {
	return owner.Descriptor.FreshnessSeconds > 0 && collectedAt.After(owner.ObservedAt.Add(time.Duration(owner.Descriptor.FreshnessSeconds)*time.Second))
}

func markStale(meta *SignalMeta) {
	if meta != nil && meta.Known {
		meta.Availability = AvailabilityStale
		meta.Stale = true
	}
}

func diagnosisObservedAt(meta SignalMeta, ownerObservedAt time.Time) time.Time {
	if !meta.ObservedAt.IsZero() {
		return meta.ObservedAt
	}
	return ownerObservedAt
}

func newDiagnosisCandidate(
	id, owner, service string,
	severity Severity,
	code, causeCode, impactCode string,
	observedAt time.Time,
	evidence DiagnosisEvidence,
	nextStepCodes ...string,
) DiagnosisCandidate {
	immediateActionCode, longTermActionCode := "diagnosis.next.refresh_evidence", "diagnosis.next.open_runbook"
	if len(nextStepCodes) > 0 {
		immediateActionCode = nextStepCodes[0]
	}
	if len(nextStepCodes) > 1 {
		longTermActionCode = nextStepCodes[1]
	}
	candidate := DiagnosisCandidate{
		CandidateID: id, Component: evidence.Key, Module: service, Owner: owner,
		Severity: severity, Confidence: diagnosisConfidence(severity, evidence), Code: code, ReasonCode: causeCode,
		DirectEvidence: []DiagnosisEvidence{evidence}, CorrelativeEvidence: []DiagnosisCorrelativeEvidence{}, Exclusions: []DiagnosisExclusion{},
		BusinessImpactCode: impactCode, ImmediateActionCode: immediateActionCode, LongTermActionCode: longTermActionCode,
		RelatedAlertIDs: []string{}, ObservedAt: observedAt,
	}
	if !observedAt.IsZero() {
		query := DiagnosisQuery{Owner: owner, Service: service, StartsAt: observedAt.Add(-15 * time.Minute), EndsAt: observedAt.Add(time.Minute)}
		candidate.TraceQuery = &query
		logQuery := query
		candidate.LogQuery = &logQuery
	}
	return candidate
}

func diagnosisConfidence(severity Severity, evidence DiagnosisEvidence) DiagnosisConfidence {
	if severity == SeverityUnknown || evidence.Availability != AvailabilityAvailable {
		return DiagnosisConfidenceUnknown
	}
	if evidence.Kind == "owner" {
		return DiagnosisConfidenceMedium
	}
	return DiagnosisConfidenceHigh
}

func cloneDiagnosisCandidates(values []DiagnosisCandidate) []DiagnosisCandidate {
	result := make([]DiagnosisCandidate, len(values))
	for index, value := range values {
		result[index] = cloneDiagnosisCandidate(value)
	}
	return result
}

func cloneDiagnosisCandidate(value DiagnosisCandidate) DiagnosisCandidate {
	value.DirectEvidence = append([]DiagnosisEvidence{}, value.DirectEvidence...)
	for index := range value.DirectEvidence {
		value.DirectEvidence[index].Values = append([]DiagnosisEvidenceValue{}, value.DirectEvidence[index].Values...)
	}
	value.CorrelativeEvidence = append([]DiagnosisCorrelativeEvidence{}, value.CorrelativeEvidence...)
	value.Exclusions = append([]DiagnosisExclusion{}, value.Exclusions...)
	value.RelatedAlertIDs = append([]string{}, value.RelatedAlertIDs...)
	if value.TraceQuery != nil {
		query := *value.TraceQuery
		value.TraceQuery = &query
	}
	if value.LogQuery != nil {
		query := *value.LogQuery
		value.LogQuery = &query
	}
	return value
}

func correlateDiagnosisAlerts(candidates []DiagnosisCandidate, alerts []ActiveAlert) {
	sortedAlerts := append([]ActiveAlert(nil), alerts...)
	SortAlerts(sortedAlerts)
	for candidateIndex := range candidates {
		candidate := &candidates[candidateIndex]
		for _, alert := range sortedAlerts {
			if !alert.CorrelatesWithCandidate(*candidate) {
				continue
			}
			candidate.CorrelativeEvidence = append(candidate.CorrelativeEvidence, DiagnosisCorrelativeEvidence{
				AlertFingerprint: alert.Fingerprint, AlertName: alert.AlertName, Owner: alert.Owner,
				Service: alert.Service, Severity: alert.Severity, ObservedAt: alert.UpdatedAt,
			})
			candidate.RelatedAlertIDs = append(candidate.RelatedAlertIDs, alert.Fingerprint)
		}
	}
}

func diagnosisCandidateLess(left, right DiagnosisCandidate) bool {
	leftActionable, rightActionable := left.IsActionable(), right.IsActionable()
	if leftActionable != rightActionable {
		return leftActionable
	}
	leftSeverity, rightSeverity := severityRank(left.Severity), severityRank(right.Severity)
	if leftSeverity != rightSeverity {
		return leftSeverity > rightSeverity
	}
	leftSpecificity, rightSpecificity := diagnosisSpecificity(left), diagnosisSpecificity(right)
	if leftSpecificity != rightSpecificity {
		return leftSpecificity > rightSpecificity
	}
	return left.CandidateID < right.CandidateID
}

func (value DiagnosisCandidate) IsActionable() bool {
	return value.Severity != SeverityUnknown && len(value.DirectEvidence) > 0 && value.DirectEvidence[0].Availability == AvailabilityAvailable
}

func (value DiagnosisCandidate) IsAggregate() bool {
	return len(value.DirectEvidence) > 0 && value.DirectEvidence[0].Kind == "owner"
}

func (value DiagnosisCandidate) IsUnexcludedCritical() bool {
	return value.IsActionable() && len(value.Exclusions) == 0 && value.Severity == SeverityCritical
}

func (value DiagnosisCandidate) SupersedesAggregate(aggregate DiagnosisCandidate) bool {
	return value.IsActionable() &&
		value.Owner == aggregate.Owner &&
		diagnosisSpecificity(value) > diagnosisSpecificity(aggregate) &&
		severityRank(value.Severity) >= severityRank(aggregate.Severity)
}

func diagnosisSpecificity(value DiagnosisCandidate) int {
	if len(value.DirectEvidence) == 0 {
		return 0
	}
	switch value.DirectEvidence[0].Kind {
	case "capacity", "queue", "dependency", "slo":
		return 3
	case "owner":
		return 2
	default:
		return 1
	}
}

func strongestSpecificCandidate(candidates []DiagnosisCandidate, aggregate DiagnosisCandidate) *DiagnosisCandidate {
	for index := range candidates {
		candidate := &candidates[index]
		if candidate.SupersedesAggregate(aggregate) {
			return candidate
		}
	}
	return nil
}

func ownerEvidence(owner OwnerObservation, availability Availability, state string) DiagnosisEvidence {
	return DiagnosisEvidence{
		Kind: "owner", Key: owner.Descriptor.Owner, State: state, Availability: availability,
		Source: "owner_snapshot", Unit: "status", ObservedAt: owner.ObservedAt, Values: []DiagnosisEvidenceValue{},
	}
}

func capacityDiagnosis(value CapacityObservation) (Severity, string, string, string, []string) {
	if value.Meta.Availability == AvailabilityStale {
		return SeverityUnknown, "capacity.stale", "diagnosis.cause.evidence_stale", "diagnosis.impact.visibility_unknown", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.review_capacity"}
	}
	if value.Meta.Availability == AvailabilityNotConfigured {
		return SeverityUnknown, "capacity.not_configured", "diagnosis.cause.capacity_unknown", "diagnosis.impact.visibility_unknown", []string{"diagnosis.next.review_capacity", "diagnosis.next.open_runbook"}
	}
	switch value.State {
	case CapacityStateExhausted:
		return SeverityCritical, "capacity.exhausted", "diagnosis.cause.capacity_exhausted", "diagnosis.impact.capacity_exhaustion", []string{"diagnosis.next.review_capacity", "diagnosis.next.expand_capacity"}
	case CapacityStateCritical:
		return SeverityCritical, "capacity.critical", "diagnosis.cause.capacity_risk", "diagnosis.impact.capacity_exhaustion", []string{"diagnosis.next.review_capacity", "diagnosis.next.expand_capacity"}
	case CapacityStateWarning:
		return SeverityWarning, "capacity.warning", "diagnosis.cause.capacity_risk", "diagnosis.impact.capacity_exhaustion", []string{"diagnosis.next.review_capacity", "diagnosis.next.open_runbook"}
	case CapacityStateUnknown:
		return SeverityUnknown, "capacity.unknown", "diagnosis.cause.capacity_unknown", "diagnosis.impact.visibility_unknown", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.review_capacity"}
	default:
		return "", "", "", "", nil
	}
}

func queueDiagnosis(value QueueObservation) (Severity, string, string, []string) {
	if value.Meta.Availability == AvailabilityStale {
		return SeverityUnknown, "queue.stale", "diagnosis.cause.evidence_stale", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.stabilize_queue"}
	}
	switch value.State {
	case QueueStateNotConverging:
		return SeverityCritical, "queue.not_converging", "diagnosis.cause.queue_not_converging", []string{"diagnosis.next.stabilize_queue", "diagnosis.next.open_runbook"}
	case QueueStateGrowing:
		return SeverityWarning, "queue.growing", "diagnosis.cause.queue_growing", []string{"diagnosis.next.stabilize_queue", "diagnosis.next.review_capacity"}
	case QueueStateUnknown:
		return SeverityUnknown, "queue.unknown", "diagnosis.cause.queue_unknown", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.stabilize_queue"}
	default:
		return "", "", "", nil
	}
}

func dependencyDiagnosis(value DependencyObservation) (Severity, string, string, []string) {
	if value.Meta.Availability == AvailabilityStale {
		return SeverityUnknown, "dependency.stale", "diagnosis.cause.evidence_stale", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.repair_dependency"}
	}
	switch value.State {
	case DependencyUnavailable:
		severity := SeverityWarning
		if value.Required {
			severity = SeverityCritical
		}
		return severity, "dependency.unavailable", "diagnosis.cause.dependency_unavailable", []string{"diagnosis.next.repair_dependency", "diagnosis.next.open_runbook"}
	case DependencyDegraded:
		return SeverityWarning, "dependency.degraded", "diagnosis.cause.dependency_degraded", []string{"diagnosis.next.repair_dependency", "diagnosis.next.open_runbook"}
	case DependencyUnknown, DependencyNotConfigured:
		return SeverityUnknown, "dependency." + string(value.State), "diagnosis.cause.dependency_unknown", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.repair_dependency"}
	default:
		return "", "", "", nil
	}
}

func (value SLOInput) HasSampleCounts() bool {
	return value.Total != nil && value.Good != nil && *value.Total > 0
}

func (value SLOInput) CanEvaluateObjective() bool {
	return value.Objective != nil && value.HasSampleCounts()
}

func sloDiagnosis(value SLOInput) (Severity, string, string, []string) {
	if value.Meta.Availability == AvailabilityStale {
		return SeverityUnknown, "slo.stale", "diagnosis.cause.evidence_stale", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.inspect_slo"}
	}
	if !value.Meta.Known {
		return SeverityUnknown, "slo." + string(value.Meta.Availability), "diagnosis.cause.slo_unknown", []string{"diagnosis.next.refresh_evidence", "diagnosis.next.inspect_slo"}
	}
	if !value.CanEvaluateObjective() {
		return "", "", "", nil
	}
	if *value.Good / *value.Total < *value.Objective {
		return SeverityCritical, "slo.below_objective", "diagnosis.cause.slo_below_objective", []string{"diagnosis.next.inspect_slo", "diagnosis.next.open_runbook"}
	}
	return "", "", "", nil
}

func capacityEvidence(value CapacityObservation) DiagnosisEvidence {
	return signalEvidence("capacity", value.Key, string(value.State), value.Meta, []numericEvidence{
		{"current", value.Current, value.Meta.Unit}, {"configured_limit", value.ConfiguredLimit, value.Meta.Unit},
		{"headroom", value.Headroom, value.Meta.Unit}, {"net_growth_rate", value.NetGrowthRate, "per_second"},
		{"exhaustion_eta_seconds", value.ExhaustionETASeconds, "seconds"},
	})
}

func queueEvidence(value QueueObservation) DiagnosisEvidence {
	return signalEvidence("queue", value.Key, string(value.State), value.Meta, []numericEvidence{
		{"depth", value.Depth, value.Meta.Unit}, {"oldest_age_seconds", value.OldestAgeSeconds, "seconds"},
		{"arrival_rate", value.ArrivalRate, "per_second"}, {"completion_rate", value.CompletionRate, "per_second"},
		{"drain_eta_seconds", value.DrainETASeconds, "seconds"},
		{"retry_count", value.RetryCount, "count"}, {"dead_letter_count", value.DeadLetterCount, "count"},
	})
}

func dependencyEvidence(value DependencyObservation) DiagnosisEvidence {
	return signalEvidence("dependency", value.Key, string(value.State), value.Meta, []numericEvidence{
		{"latency_seconds", value.LatencySeconds, "seconds"}, {"error_ratio", value.ErrorRatio, "ratio"},
	})
}

func sloEvidence(value SLOInput) DiagnosisEvidence {
	var success *float64
	if value.Total != nil && value.Good != nil && *value.Total > 0 {
		calculated := *value.Good / *value.Total
		success = &calculated
	}
	return signalEvidence("slo", value.Key, "evaluated", value.Meta, []numericEvidence{
		{"objective", value.Objective, "ratio"}, {"total", value.Total, value.Meta.Unit}, {"good", value.Good, value.Meta.Unit},
		{"bad", value.Bad, value.Meta.Unit}, {"success_ratio", success, "ratio"},
	})
}

type numericEvidence struct {
	key   string
	value *float64
	unit  string
}

func signalEvidence(kind, key, state string, meta SignalMeta, numbers []numericEvidence) DiagnosisEvidence {
	values := make([]DiagnosisEvidenceValue, 0, len(numbers))
	for _, number := range numbers {
		if number.value != nil {
			values = append(values, DiagnosisEvidenceValue{Key: number.key, Value: *number.value, Unit: number.unit})
		}
	}
	return DiagnosisEvidence{
		Kind: kind, Key: key, State: state, Availability: meta.Availability, Source: meta.Source,
		Unit: meta.Unit, ObservedAt: meta.ObservedAt, Values: values,
	}
}

func severityRank(value Severity) int {
	switch value {
	case SeverityCritical:
		return 4
	case SeverityWarning:
		return 3
	case SeverityUnknown:
		return 2
	default:
		return 1
	}
}
