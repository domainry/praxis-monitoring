package monitoring

import (
	"errors"
	"net"
	"net/url"
	"sort"
	"strings"

	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
	protocol "github.com/domainry/praxis-protocol/go/v9"
)

const (
	Audience           = "praxis-monitoring"
	ManagementBasePath = "/api/monitoring-management/v1"
	minimumACR         = "identity.authenticated"

	CapabilityOverviewRead      = "monitoring.overview.read"
	CapabilityExpertLinkRead    = "monitoring.expert_link.read"
	CapabilityAlertAcknowledge  = "monitoring.alert.acknowledge"
	CapabilityIncidentNote      = "monitoring.incident.note"
	CapabilityMaintenanceManage = "monitoring.maintenance.manage"
)

type endpointPolicy struct {
	protocol.ManagementEndpointSecurityPolicy
	Capability string
	Operation  string
}

var managementPolicies = []endpointPolicy{
	readPolicy("monitoring.history.read", ManagementBasePath+"/history", CapabilityOverviewRead, "history", []string{"window"}),
	readPolicy("monitoring.overview.read", ManagementBasePath+"/overview", CapabilityOverviewRead, "overview", nil),
	readPolicy("monitoring.expert_link.read", ManagementBasePath+"/expert-links", CapabilityExpertLinkRead, "expert_link", []string{"kind", "trace_id", "service", "from_ms", "to_ms"}),
	readPolicy("monitoring.traces.search", ManagementBasePath+"/traces/search", CapabilityExpertLinkRead, "traces_search", []string{"service", "trace_id", "from_ms", "to_ms", "limit"}),
	readPolicy("monitoring.traces.detail", ManagementBasePath+"/traces/detail", CapabilityExpertLinkRead, "traces_detail", []string{"trace_id"}),
	readPolicy("monitoring.diagnosis_link.read", ManagementBasePath+"/diagnosis-links", CapabilityExpertLinkRead, "diagnosis_expert_link", []string{"kind", "candidate_id"}),
	readPolicy("monitoring.diagnosis.ai.read", ManagementBasePath+"/diagnosis/ai", CapabilityOverviewRead, "diagnosis_ai", []string{"alert_fingerprint", "alert_starts_at"}),
	readPolicy("monitoring.incident.timeline.read", ManagementBasePath+"/alerts/incident-timeline", CapabilityOverviewRead, "incident_timeline", []string{"alert_fingerprint", "alert_starts_at"}),
	readPolicy("monitoring.maintenance.list", ManagementBasePath+"/maintenance-windows", CapabilityMaintenanceManage, "maintenance_list", []string{"page", "page_size"}),
	writePolicy(domain.ManagementPolicyAlertAcknowledge, ManagementBasePath+"/alerts/acknowledgements", CapabilityAlertAcknowledge, "acknowledge", false, fields(
		field("/alert_fingerprint", protocol.ManagementContentOpaqueID, true, 16),
		field("/alert_starts_at", protocol.ManagementContentOpaqueID, true, 40),
		field("/reason", protocol.ManagementContentPlainText, true, 512),
	)),
	writePolicy(domain.ManagementPolicyIncidentNote, ManagementBasePath+"/incidents/notes", CapabilityIncidentNote, "append_note", false, fields(
		field("/alert_fingerprint", protocol.ManagementContentOpaqueID, true, 16),
		field("/alert_starts_at", protocol.ManagementContentOpaqueID, true, 40),
		field("/body", protocol.ManagementContentPlainText, true, 2000),
	)),
	writePolicy(domain.ManagementPolicyMaintenanceCreate, ManagementBasePath+"/maintenance-windows", CapabilityMaintenanceManage, "maintenance_create", false, fields(
		field("/owner", protocol.ManagementContentOpaqueID, true, 191),
		field("/service_name", protocol.ManagementContentOpaqueID, false, 191),
		field("/alert_name", protocol.ManagementContentOpaqueID, false, 191),
		field("/reason", protocol.ManagementContentPlainText, true, 512),
		field("/starts_at", protocol.ManagementContentOpaqueID, true, 24),
		field("/ends_at", protocol.ManagementContentOpaqueID, true, 24),
	)),
	writePolicy(domain.ManagementPolicyMaintenanceCancel, ManagementBasePath+"/maintenance-windows/cancel", CapabilityMaintenanceManage, "maintenance_cancel", true, fields(
		field("/window_id", protocol.ManagementContentOpaqueID, true, 191),
	)),
}

func buildPolicies(origins []string, development bool) ([]endpointPolicy, error) {
	allowedOrigins, err := normalizeOrigins(origins, development)
	if err != nil {
		return nil, err
	}
	values := append([]endpointPolicy(nil), managementPolicies...)
	security := make([]protocol.ManagementEndpointSecurityPolicy, len(values))
	for index := range values {
		values[index].CORS.AllowedOrigins = append([]string(nil), allowedOrigins...)
		security[index] = values[index].ManagementEndpointSecurityPolicy
	}
	if err = (protocol.ManagementSecurityAPISchema{Policies: security}).Validate(); err != nil {
		return nil, errors.New("monitoring management endpoint policies are invalid")
	}
	return values, nil
}

func readPolicy(id, path, capability, operation string, allowedQueryParameters []string) endpointPolicy {
	return endpointPolicy{
		ManagementEndpointSecurityPolicy: protocol.ManagementEndpointSecurityPolicy{
			ContractVersion: protocol.ManagementEndpointSecurityContractVersion,
			ID:              id, Kind: protocol.ManagementEndpointRead, Method: protocol.ManagementMethodGet, PathPattern: path, Audience: Audience,
			ExactPermission: permission(capability), Assurance: protocol.ManagementAssurancePolicy{MinimumACR: minimumACR},
			CredentialMode:         protocol.ManagementCredentialBearerOnly,
			CORS:                   protocol.ManagementCORSPolicy{Mode: protocol.ManagementCORSExactOrigins},
			CSRF:                   protocol.ManagementCSRFNotApplicableBearerOnly,
			AllowedQueryParameters: allowedQueryParameters,
			Body:                   protocol.ManagementBodyPolicy{DTOPolicyID: id + ".v1"},
			Idempotency:            protocol.ManagementIdempotencyNotApplicable,
			RateLimit:              protocol.ManagementRateLimitPolicy{MaximumRequests: 120, WindowSeconds: 60},
			Audit:                  protocol.ManagementAuditPolicy{SuccessEvent: id + ".succeeded", RejectionEvent: "monitoring.management.rejected"},
		},
		Capability: capability, Operation: operation,
	}
}

func writePolicy(id, path, capability, operation string, versionRequired bool, bodyFields []protocol.ManagementFieldPolicy) endpointPolicy {
	contentType := "application/json"
	return endpointPolicy{
		ManagementEndpointSecurityPolicy: protocol.ManagementEndpointSecurityPolicy{
			ContractVersion: protocol.ManagementEndpointSecurityContractVersion,
			ID:              id, Kind: protocol.ManagementEndpointWrite, Method: protocol.ManagementMethodPost, PathPattern: path, Audience: Audience,
			ExactPermission: permission(capability), Assurance: protocol.ManagementAssurancePolicy{MinimumACR: minimumACR, ReauthorizationRequired: true},
			CredentialMode: protocol.ManagementCredentialBearerOnly,
			CORS: protocol.ManagementCORSPolicy{
				Mode: protocol.ManagementCORSExactOrigins, RequireOrigin: true,
			},
			CSRF: protocol.ManagementCSRFNotApplicableBearerOnly,
			Body: protocol.ManagementBodyPolicy{
				MaximumBytes: 8 << 10, ContentType: &contentType, StrictJSON: true, DTOPolicyID: id + ".v1", Fields: bodyFields,
			},
			Idempotency:             protocol.ManagementIdempotencyRequired,
			ExpectedVersionRequired: versionRequired,
			RateLimit:               protocol.ManagementRateLimitPolicy{MaximumRequests: 30, WindowSeconds: 60},
			Audit:                   protocol.ManagementAuditPolicy{SuccessEvent: id + ".succeeded", RejectionEvent: "monitoring.management.rejected"},
		},
		Capability: capability, Operation: operation,
	}
}

func permission(capability string) protocol.ManagementPermission {
	separator := strings.LastIndexByte(capability, '.')
	return protocol.ManagementPermission{Resource: capability[:separator], Action: capability[separator+1:]}
}

func field(pointer string, kind protocol.ManagementContentKind, required bool, maximum uint64) protocol.ManagementFieldPolicy {
	minimum := uint64(0)
	if required {
		minimum = 1
	}
	return protocol.ManagementFieldPolicy{JSONPointer: pointer, Kind: kind, Required: required, MinimumBytes: minimum, MaximumBytes: maximum}
}

func fields(values ...protocol.ManagementFieldPolicy) []protocol.ManagementFieldPolicy { return values }

func normalizeOrigins(values []string, development bool) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		parsed, err := url.Parse(strings.TrimSpace(value))
		if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawPath != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, errors.New("monitoring management origin is invalid")
		}
		scheme := strings.ToLower(parsed.Scheme)
		host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
		address := net.ParseIP(host)
		loopback := host == "localhost" || address != nil && address.IsLoopback()
		if scheme != "https" && (!development || scheme != "http" || !loopback) || parsed.Host != strings.ToLower(parsed.Host) || host == "" {
			return nil, errors.New("monitoring management origin is unsafe")
		}
		origin := scheme + "://" + parsed.Host
		if _, duplicate := seen[origin]; duplicate {
			return nil, errors.New("monitoring management origin is duplicated")
		}
		seen[origin] = struct{}{}
		result = append(result, origin)
	}
	if len(result) == 0 {
		return nil, errors.New("monitoring management origins are required")
	}
	sort.Strings(result)
	return result, nil
}
