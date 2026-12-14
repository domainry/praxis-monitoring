package monitoring

import (
	"context"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type BuildExpertLinkCapabilities interface {
	Build(context.Context, string, domain.ExpertLinkRequest, time.Time) (domain.ExpertLink, error)
}

type BuildDiagnosisExpertLinkCapabilities interface {
	Build(context.Context, string, domain.ExpertLinkRequest, time.Time) (domain.ExpertLink, error)
	Collect(context.Context, string) []domain.TargetSnapshot
	QueryExemplar(context.Context, string, domain.ExemplarLookupRequest) (domain.TraceExemplar, error)
}

func BuildExpertLink(
	ctx context.Context,
	capabilities BuildExpertLinkCapabilities,
	tenantID string,
	request domain.ExpertLinkRequest,
	now time.Time,
) (domain.ExpertLink, error) {
	scope := domain.EvaluationScope{TenantID: tenantID, At: now}
	if ctx == nil || capabilities == nil || !scope.IsValid() || !request.IsValid() {
		return domain.ExpertLink{}, domain.ErrInvalidExpertLink
	}
	return capabilities.Build(ctx, tenantID, request, now.UTC())
}

func BuildDiagnosisExpertLink(
	ctx context.Context,
	capabilities BuildDiagnosisExpertLinkCapabilities,
	tenantID string,
	request domain.DiagnosisExpertLinkRequest,
	now time.Time,
) (domain.ExpertLink, error) {
	scope := domain.EvaluationScope{TenantID: tenantID, At: now}
	if ctx == nil || capabilities == nil || !scope.IsValid() || !request.IsValid() {
		return domain.ExpertLink{}, domain.ErrInvalidExpertLink
	}
	candidates := make([]domain.DiagnosisCandidate, 0)
	for _, snapshot := range capabilities.Collect(ctx, tenantID) {
		candidates = append(candidates, domain.DiagnoseCandidates(snapshot)...)
	}
	report := domain.BuildDiagnosisReport(candidates, nil)
	for _, candidate := range report.Candidates {
		if candidate.CandidateID != request.CandidateID {
			continue
		}
		query := candidate.TraceQuery
		if request.Kind == domain.ExpertLinkLogs {
			query = candidate.LogQuery
		}
		if query == nil {
			return domain.ExpertLink{}, domain.ErrInvalidExpertLink
		}
		traceID := ""
		exemplar, exemplarErr := capabilities.QueryExemplar(ctx, tenantID, domain.ExemplarLookupRequest{
			Service:  query.Service,
			StartsAt: query.StartsAt,
			EndsAt:   query.EndsAt,
		})
		if exemplarErr == nil && exemplar.Validate() == nil {
			traceID = exemplar.TraceID
		}
		return capabilities.Build(ctx, tenantID, domain.ExpertLinkRequest{
			Kind: request.Kind, TraceID: traceID, Service: query.Service, StartsAt: query.StartsAt, EndsAt: query.EndsAt,
		}, now.UTC())
	}
	return domain.ExpertLink{}, domain.ErrInvalidExpertLink
}
