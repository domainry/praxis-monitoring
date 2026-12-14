package monitoring

import (
	"context"
	"errors"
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
	return domain.AttachAIDiagnosis(report, result)
}
