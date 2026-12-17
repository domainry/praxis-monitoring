package monitoring

import (
	"context"
	"errors"
	"sort"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type BuildOverviewCapabilities interface {
	Collect(context.Context, string) []domain.TargetSnapshot
	ListActive(context.Context, string) ([]domain.ActiveAlert, error)
	Read(context.Context, string, time.Time) (domain.PipelineSnapshot, error)
}

type AlertFeed = domain.AlertFeed
type Overview = domain.Overview

func BuildOverview(ctx context.Context, capabilities BuildOverviewCapabilities, tenantID string, now time.Time) (Overview, error) {
	scope := domain.EvaluationScope{TenantID: tenantID, At: now}
	if ctx == nil || capabilities == nil || !scope.IsValid() {
		return Overview{}, errors.New("monitoring overview dependencies are required")
	}
	result := Overview{
		GeneratedAt: now.UTC(), Status: "healthy",
		Alerts:   domain.AlertFeed{Availability: domain.AlertUnavailable, CheckedAt: now.UTC(), Items: []domain.ActiveAlert{}},
		Pipeline: domain.EmptyPipeline(domain.PipelineUnavailable, now),
	}
	candidates := make([]domain.DiagnosisCandidate, 0)
	type alertResult struct {
		values []domain.ActiveAlert
		err    error
	}
	type pipelineResult struct {
		value domain.PipelineSnapshot
		err   error
	}
	snapshotsChannel := make(chan []domain.TargetSnapshot, 1)
	alertsChannel := make(chan alertResult, 1)
	pipelineChannel := make(chan pipelineResult, 1)
	go func() { snapshotsChannel <- capabilities.Collect(ctx, tenantID) }()
	go func() {
		values, err := capabilities.ListActive(ctx, tenantID)
		alertsChannel <- alertResult{values: values, err: err}
	}()
	go func() {
		value, err := capabilities.Read(ctx, tenantID, now.UTC())
		pipelineChannel <- pipelineResult{value: value, err: err}
	}()
	for _, snapshot := range <-snapshotsChannel {
		snapshot = domain.ApplyFreshness(snapshot)
		result.TargetCount++
		candidates = append(candidates, domain.DiagnoseCandidates(snapshot)...)
		if snapshot.FailureCode != "" {
			result.UnknownOwnerCount++
			continue
		}
		for _, owner := range snapshot.Envelope.Owners {
			switch owner.Status {
			case domain.OwnerStatusHealthy:
				result.HealthyOwnerCount++
			case domain.OwnerStatusUnknown:
				result.UnknownOwnerCount++
			}
			result.Capacities = append(result.Capacities, owner.Capacities...)
			result.Queues = append(result.Queues, owner.Queues...)
			result.Dependencies = append(result.Dependencies, owner.Dependencies...)
			result.SLOInputs = append(result.SLOInputs, owner.SLOInputs...)
		}
	}
	sort.Slice(result.Capacities, func(left, right int) bool {
		return result.Capacities[left].Owner+result.Capacities[left].Key < result.Capacities[right].Owner+result.Capacities[right].Key
	})
	sort.Slice(result.Queues, func(left, right int) bool {
		return result.Queues[left].Owner+result.Queues[left].Key < result.Queues[right].Owner+result.Queues[right].Key
	})
	sort.Slice(result.Dependencies, func(left, right int) bool {
		return result.Dependencies[left].Owner+result.Dependencies[left].Key < result.Dependencies[right].Owner+result.Dependencies[right].Key
	})
	sort.Slice(result.SLOInputs, func(left, right int) bool {
		return result.SLOInputs[left].Owner+result.SLOInputs[left].Key < result.SLOInputs[right].Owner+result.SLOInputs[right].Key
	})
	alertRead := <-alertsChannel
	switch {
	case alertRead.err == nil:
		result.Alerts.Availability = domain.AlertAvailable
		result.Alerts.Items = alertRead.values
	case errors.Is(alertRead.err, domain.ErrAlertSourceNotConfigured):
		result.Alerts.Availability = domain.AlertNotConfigured
	default:
		result.Alerts.Availability = domain.AlertUnavailable
	}
	result.Diagnosis = domain.BuildDiagnosisReport(candidates, result.Alerts.Items)
	switch result.Diagnosis.Status {
	case domain.DiagnosisCritical:
		result.Status = "critical"
	case domain.DiagnosisDegraded, domain.DiagnosisIncomplete:
		result.Status = "degraded"
	}
	if result.Alerts.Availability != domain.AlertAvailable && result.Status == "healthy" {
		result.Status = "degraded"
	}
	for _, alert := range result.Alerts.Items {
		if alert.Severity == domain.SeverityCritical {
			result.Status = "critical"
			break
		}
		if alert.Severity == domain.SeverityWarning && result.Status == "healthy" {
			result.Status = "degraded"
		}
	}
	if result.TargetCount == 0 && result.Status == "healthy" {
		result.Status = "degraded"
	}
	pipelineRead := <-pipelineChannel
	switch {
	case pipelineRead.err == nil && pipelineRead.value.Validate() == nil:
		result.Pipeline = pipelineRead.value
		if result.Pipeline.DataSource == "" {
			result.Pipeline.RefreshFreshnessMetadata("prometheus", result.Pipeline.LastSuccessAt)
		}
	case errors.Is(pipelineRead.err, domain.ErrPipelineNotConfigured):
		result.Pipeline = domain.EmptyPipeline(domain.PipelineNotConfigured, now)
	default:
		result.Pipeline = domain.EmptyPipeline(domain.PipelineUnavailable, now)
	}
	if result.Pipeline.Availability != domain.PipelineAvailable && result.Status == "healthy" {
		result.Status = "degraded"
	}
	for _, component := range result.Pipeline.Components {
		if component.State != domain.PipelineComponentHealthy && result.Status == "healthy" {
			result.Status = "degraded"
		}
	}
	return result, nil
}
