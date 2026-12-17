package monitoring

import (
	"context"
	"errors"
	"strings"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type DiagnoseReportWithAICapabilities interface {
	Diagnose(context.Context, string, domain.AIDiagnosisEvidence, time.Time) domain.AIDiagnosisResult
}

type BuildAIDiagnosisCapabilities interface {
	Collect(context.Context, string) []domain.TargetSnapshot
	ListActive(context.Context, string) ([]domain.ActiveAlert, error)
	Diagnose(context.Context, string, domain.AIDiagnosisEvidence, time.Time) domain.AIDiagnosisResult
}

func BuildAIDiagnosis(ctx context.Context, capabilities BuildAIDiagnosisCapabilities, tenantID string, now time.Time) (domain.DiagnosisWithAI, error) {
	scope := domain.EvaluationScope{TenantID: tenantID, At: now}
	if ctx == nil || capabilities == nil || !scope.IsValid() {
		return domain.DiagnosisWithAI{}, errors.New("monitoring AI diagnosis dependencies are required")
	}
	type alertResult struct {
		values []domain.ActiveAlert
		err    error
	}
	snapshotsChannel := make(chan []domain.TargetSnapshot, 1)
	alertsChannel := make(chan alertResult, 1)
	go func() { snapshotsChannel <- capabilities.Collect(ctx, tenantID) }()
	go func() {
		values, err := capabilities.ListActive(ctx, tenantID)
		alertsChannel <- alertResult{values: values, err: err}
	}()

	candidates := make([]domain.DiagnosisCandidate, 0)
	for _, snapshot := range <-snapshotsChannel {
		candidates = append(candidates, domain.DiagnoseCandidates(snapshot)...)
	}
	alertRead := <-alertsChannel
	var alerts []domain.ActiveAlert
	if alertRead.err == nil {
		alerts = alertRead.values
	}
	deterministic := domain.BuildDiagnosisReport(candidates, alerts)
	return DiagnoseReportWithAI(ctx, capabilities, tenantID, deterministic, now.UTC()), nil
}

func DiagnoseReportWithAI(
	ctx context.Context,
	capabilities DiagnoseReportWithAICapabilities,
	tenantID string,
	report domain.DiagnosisReport,
	now time.Time,
) domain.DiagnosisWithAI {
	scope := domain.EvaluationScope{TenantID: tenantID, At: now}
	if ctx == nil || capabilities == nil || !scope.IsValid() {
		return domain.AttachAIDiagnosis(report, domain.AIDiagnosisResult{Status: domain.AIDiagnosisDisabled})
	}
	evidence, ok := domain.BuildAIDiagnosisEvidence(report)
	if !ok {
		return domain.AttachAIDiagnosis(report, domain.AIDiagnosisResult{
			Status: domain.AIDiagnosisDisabled,
			Reason: "no_actionable_diagnosis",
		})
	}

	result := capabilities.Diagnose(ctx, tenantID, evidence, now.UTC())
	return domain.AttachAIDiagnosis(report, validatedAdvice(result, evidence))
}
func validatedAdvice(result domain.AIDiagnosisResult, evidence domain.AIDiagnosisEvidence) domain.AIDiagnosisResult {
	switch result.Status {
	case domain.AIDiagnosisAvailable:
		if result.Advisory == nil || domain.ValidateAIDiagnosisAdvisory(*result.Advisory, evidence) != nil {
			result = domain.AIDiagnosisResult{
				Status: domain.AIDiagnosisQuarantined,
				Reason: "policy_violation",
			}
		}
	case domain.AIDiagnosisDisabled, domain.AIDiagnosisUnavailable, domain.AIDiagnosisQuarantined:
		result.Advisory = nil
	default:
		result = domain.AIDiagnosisResult{
			Status: domain.AIDiagnosisUnavailable,
			Reason: "invalid_status",
		}
	}
	return result
}

// The selected occurrence is resolved from the current tenant's Alertmanager feed.
// Never substitute the global primary diagnosis or send the raw alert body.
func AnalyzeAlert(ctx context.Context, c DiagnoseReportWithAICapabilities, tenant string, a domain.ActiveAlert, metrics []domain.DiagnosisEvidenceValue, now time.Time) domain.AlertAnalysis {
	result := domain.AlertAnalysis{Metrics: metrics, AI: domain.AIDiagnosisResult{Status: domain.AIDiagnosisDisabled, Reason: "no_actionable_diagnosis"}}
	if len(metrics) == 0 {
		return result
	}
	status := domain.DiagnosisDegraded
	if a.Severity == domain.SeverityCritical {
		status = domain.DiagnosisCritical
	}
	evidence := domain.AIDiagnosisEvidence{ContractVersion: domain.AIDiagnosisEvidenceContractVersion, DiagnosisStatus: status, DiagnosisCode: strings.ToLower(a.AlertName), ReasonCode: "active_alert", Severity: a.Severity, OwnerKey: a.Owner, SignalKind: "owner", SignalKey: a.Owner, SignalState: "active", Availability: domain.AvailabilityAvailable, Metrics: metrics, StaticRunbookHints: []string{}}
	if evidence.Validate() != nil {
		return result
	}
	result.AI = validatedAdvice(c.Diagnose(ctx, tenant, evidence, now.UTC()), evidence)
	return result
}
