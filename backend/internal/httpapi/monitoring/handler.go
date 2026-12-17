package monitoring

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	identitysdk "github.com/domainry/domainry-identity-sdk"
	identitymiddleware "github.com/domainry/domainry-identity-sdk/httpmiddleware"
	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
	protocol "github.com/domainry/praxis-protocol/go/v9"
	"github.com/domainry/praxis-protocol/go/v9/managementhttp"
)

type Application interface {
	History(context.Context, string, string) (monitoringdomain.History, error)
	Overview(context.Context, string) (monitoringdomain.Overview, error)
	AlertAnalysis(context.Context, string, string, time.Time) (monitoringdomain.AlertAnalysis, error)
	AIDiagnosis(context.Context, string) (monitoringdomain.DiagnosisWithAI, error)
	ExpertLink(context.Context, string, monitoringdomain.ExpertLinkRequest) (monitoringdomain.ExpertLink, error)
	DiagnosisExpertLink(context.Context, string, monitoringdomain.DiagnosisExpertLinkRequest) (monitoringdomain.ExpertLink, error)
	IncidentTimeline(context.Context, string, string, time.Time) (domain.IncidentTimeline, error)
	Acknowledge(context.Context, domain.Principal, string, time.Time, string, string, domain.ManagementSecurityEvent) (domain.Acknowledgement, bool, error)
	AppendNote(context.Context, domain.Principal, string, time.Time, string, string, domain.ManagementSecurityEvent) (domain.OperatorNote, bool, error)
	CreateMaintenance(context.Context, domain.Principal, string, string, string, string, time.Time, time.Time, string, domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error)
	CancelMaintenance(context.Context, domain.Principal, string, uint64, string, domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error)
	ListMaintenance(context.Context, string, int, int) ([]domain.MaintenanceWindow, int64, error)
}

type SecurityStore interface {
	AllowManagementRequest(context.Context, domain.ManagementRateLimitRequest) (domain.ManagementRateLimitDecision, error)
	RecordManagementSecurityEvent(context.Context, domain.ManagementSecurityEvent) error
}

type Clock interface{ Now() time.Time }

type maintenanceListResponse struct {
	Items    []domain.MaintenanceWindow `json:"items"`
	Total    int64                      `json:"total"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"page_size"`
}

type Dependencies struct {
	Authenticator  identitysdk.PrincipalAuthenticator
	Authorization  identitysdk.Authorization
	Application    Application
	Security       SecurityStore
	Clock          Clock
	AllowedOrigins []string
	Development    bool
}

type Handler struct {
	application   Application
	authorization identitysdk.Authorization
	security      SecurityStore
	clock         Clock
	transport     http.Handler
}

type policyContextKey struct{}

func New(dependencies Dependencies) (*Handler, error) {
	if dependencies.Authenticator == nil || dependencies.Authorization == nil || dependencies.Application == nil || dependencies.Security == nil || dependencies.Clock == nil {
		return nil, errors.New("monitoring management dependencies are required")
	}
	policies, err := buildPolicies(dependencies.AllowedOrigins, dependencies.Development)
	if err != nil {
		return nil, err
	}
	handler := &Handler{application: dependencies.Application, authorization: dependencies.Authorization, security: dependencies.Security, clock: dependencies.Clock}
	identity, err := identitymiddleware.New(dependencies.Authenticator, identitymiddleware.WithErrorWriter(handler.identityError))
	if err != nil {
		return nil, err
	}
	securityPolicies := make([]protocol.ManagementEndpointSecurityPolicy, len(policies))
	for index, policy := range policies {
		securityPolicies[index] = policy.ManagementEndpointSecurityPolicy
	}
	registry, err := managementhttp.New(managementhttp.Config{
		Policies: securityPolicies, Reject: writeTransportRejection, Observe: handler.observeTransportRejection,
		Principal: func(ctx context.Context) managementhttp.PrincipalFacts {
			principal, ok := identitysdk.PrincipalFromContext(ctx)
			if !ok {
				return managementhttp.PrincipalFacts{}
			}
			return managementhttp.PrincipalFacts{TenantID: principal.TenantID, UserID: principal.UserID, AuthorizationRevision: principal.AuthorizationRevision}
		},
	})
	if err != nil {
		return nil, err
	}
	for _, current := range policies {
		policy := current
		var endpoint http.Handler = http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) { handler.serve(response, request, policy) })
		endpoint = identity.RequirePermission(policy.Capability, endpoint)
		endpoint = identity.RequirePasswordChanged(endpoint)
		endpoint = identity.Authenticate(endpoint)
		endpoint = handler.requireAccept(endpoint)
		endpoint = withPolicy(policy, endpoint)
		if err = registry.Handle(policy.ID, endpoint); err != nil {
			return nil, err
		}
	}
	handler.transport, err = registry.Handler()
	if err != nil {
		return nil, err
	}
	return handler, nil
}

func (handler *Handler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	handler.transport.ServeHTTP(response, request)
}

func (handler *Handler) serve(response http.ResponseWriter, request *http.Request, policy endpointPolicy) {
	principal, ok := principalFromRequest(request, policy.Capability, handler.clock.Now())
	if !ok {
		handler.reject(response, request, policy, domain.Principal{}, http.StatusForbidden, "permission_denied", "authorization_denied")
		return
	}
	if !handler.allow(response, request, policy, principal) {
		return
	}
	if policy.Kind == protocol.ManagementEndpointWrite && !handler.reauthorize(response, request, policy, principal) {
		return
	}
	var successAudit domain.ManagementSecurityEvent
	if policy.Kind == protocol.ManagementEndpointWrite {
		var err error
		successAudit, err = handler.newSecurityEvent(policy, principal, policy.Audit.SuccessEvent, requestOriginDigest(request))
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusServiceUnavailable, "audit_unavailable", "audit_unavailable")
			return
		}
	}
	switch policy.Operation {
	case "traces_search":
		value, status, code := handleTracesSearch(request.Context(), principal.TenantID, request.URL.RawQuery)
		if status != http.StatusOK {
			handler.reject(response, request, policy, principal, status, code, code)
			return
		}
		writeJSON(response, http.StatusOK, value)
		return
	case "traces_detail":
		value, status, code := handleTracesDetail(request.Context(), principal.TenantID, request.URL.RawQuery)
		if status != http.StatusOK {
			handler.reject(response, request, policy, principal, status, code, code)
			return
		}
		writeJSON(response, http.StatusOK, value)
		return
	case "history":
		query, err := url.ParseQuery(request.URL.RawQuery)
		window := query.Get("window")
		if err != nil || len(query) != 1 || len(query["window"]) != 1 || (window != "24h" && window != "7d") {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "query_invalid")
			return
		}
		value, err := handler.application.History(request.Context(), principal.TenantID, window)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
	case "overview":
		value, err := handler.application.Overview(request.Context(), principal.TenantID)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
	case "maintenance_list":
		page, pageSize, err := parseMaintenancePaginationQuery(request)
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "query_invalid")
			return
		}
		items, total, err := handler.application.ListMaintenance(request.Context(), principal.TenantID, page, pageSize)
		handler.writeResult(response, request, policy, principal, http.StatusOK, maintenanceListResponse{Items: items, Total: total, Page: page, PageSize: pageSize}, false, err)
	case "expert_link":
		input, err := parseExpertLinkRequest(request)
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "query_invalid")
			return
		}
		value, err := handler.application.ExpertLink(request.Context(), principal.TenantID, input)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
	case "diagnosis_expert_link":
		input, err := parseDiagnosisExpertLinkRequest(request)
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "diagnosis_query_invalid")
			return
		}
		value, err := handler.application.DiagnosisExpertLink(request.Context(), principal.TenantID, input)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
	case "diagnosis_ai":
		if request.URL.RawQuery != "" {
			fingerprint, started, err := parseAlertOccurrenceRequest(request)
			if err != nil {
				handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "alert_occurrence_invalid")
				return
			}
			value, err := handler.application.AlertAnalysis(request.Context(), principal.TenantID, fingerprint, started)
			handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
			return
		}
		value, err := handler.application.AIDiagnosis(request.Context(), principal.TenantID)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
	case "incident_timeline":
		fingerprint, startsAt, err := parseAlertOccurrenceRequest(request)
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "alert_occurrence_invalid")
			return
		}
		value, err := handler.application.IncidentTimeline(request.Context(), principal.TenantID, fingerprint, startsAt)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, false, err)
	case "acknowledge":
		var input struct {
			AlertFingerprint string `json:"alert_fingerprint"`
			AlertStartsAt    string `json:"alert_starts_at"`
			Reason           string `json:"reason"`
		}
		if !handler.decode(response, request, policy, principal, &input) {
			return
		}
		alertStartsAt, err := parseCanonicalTimestamp(input.AlertStartsAt)
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "alert_occurrence_invalid")
			return
		}
		value, replayed, err := handler.application.Acknowledge(request.Context(), principal, input.AlertFingerprint, alertStartsAt, input.Reason, request.Header.Get("Idempotency-Key"), successAudit)
		handler.writeResult(response, request, policy, principal, http.StatusCreated, value, replayed, err)
	case "append_note":
		var input struct {
			AlertFingerprint string `json:"alert_fingerprint"`
			AlertStartsAt    string `json:"alert_starts_at"`
			Body             string `json:"body"`
		}
		if !handler.decode(response, request, policy, principal, &input) {
			return
		}
		alertStartsAt, err := parseCanonicalTimestamp(input.AlertStartsAt)
		if err != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "alert_occurrence_invalid")
			return
		}
		value, replayed, err := handler.application.AppendNote(request.Context(), principal, input.AlertFingerprint, alertStartsAt, input.Body, request.Header.Get("Idempotency-Key"), successAudit)
		handler.writeResult(response, request, policy, principal, http.StatusCreated, value, replayed, err)
	case "maintenance_create":
		var input struct {
			Owner       string `json:"owner"`
			ServiceName string `json:"service_name"`
			AlertName   string `json:"alert_name"`
			Reason      string `json:"reason"`
			StartsAt    string `json:"starts_at"`
			EndsAt      string `json:"ends_at"`
		}
		if !handler.decode(response, request, policy, principal, &input) {
			return
		}
		startsAt, startsErr := parseCanonicalMillisecondTimestamp(input.StartsAt)
		endsAt, endsErr := parseCanonicalMillisecondTimestamp(input.EndsAt)
		if startsErr != nil || endsErr != nil {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "maintenance_time_invalid")
			return
		}
		value, replayed, err := handler.application.CreateMaintenance(request.Context(), principal, input.Owner, input.ServiceName, input.AlertName, input.Reason, startsAt, endsAt, request.Header.Get("Idempotency-Key"), successAudit)
		handler.writeResult(response, request, policy, principal, http.StatusCreated, value, replayed, err)
	case "maintenance_cancel":
		var input struct {
			WindowID string `json:"window_id"`
		}
		if !handler.decode(response, request, policy, principal, &input) {
			return
		}
		rawVersion := request.Header.Get("If-Match")
		version, err := strconv.ParseUint(rawVersion, 10, 64)
		if err != nil || version == 0 || strconv.FormatUint(version, 10) != rawVersion {
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "version_invalid")
			return
		}
		value, replayed, err := handler.application.CancelMaintenance(request.Context(), principal, input.WindowID, version, request.Header.Get("Idempotency-Key"), successAudit)
		handler.writeResult(response, request, policy, principal, http.StatusOK, value, replayed, err)
	default:
		writeError(response, http.StatusNotFound, "not_found")
	}
}

func (handler *Handler) decode(response http.ResponseWriter, request *http.Request, policy endpointPolicy, principal domain.Principal, target any) bool {
	if err := managementhttp.DecodeStrictJSON(request, policy.ManagementEndpointSecurityPolicy, target); err != nil {
		handler.reject(response, request, policy, principal, http.StatusBadRequest, managementhttp.DecodeErrorCode(err), "body_invalid")
		return false
	}
	return true
}

func (handler *Handler) allow(response http.ResponseWriter, request *http.Request, policy endpointPolicy, principal domain.Principal) bool {
	decision, err := handler.security.AllowManagementRequest(request.Context(), domain.ManagementRateLimitRequest{
		TenantID: principal.TenantID, UserID: principal.UserID, EndpointPolicy: policy.ID,
		Maximum: policy.RateLimit.MaximumRequests, Window: time.Duration(policy.RateLimit.WindowSeconds) * time.Second, Now: handler.clock.Now(),
	})
	if err != nil {
		handler.reject(response, request, policy, principal, http.StatusServiceUnavailable, "rate_limit_unavailable", "rate_limit_unavailable")
		return false
	}
	if !decision.Allowed {
		response.Header().Set("Retry-After", strconv.FormatInt(max(1, int64((decision.RetryAfter+time.Second-1)/time.Second)), 10))
		handler.reject(response, request, policy, principal, http.StatusTooManyRequests, "rate_limited", "rate_limited")
		return false
	}
	return true
}

func (handler *Handler) reauthorize(response http.ResponseWriter, request *http.Request, policy endpointPolicy, principal domain.Principal) bool {
	identity, ok := identitysdk.RequestIdentityFromContext(request.Context())
	if !ok || identity.Principal.TenantID != principal.TenantID || identity.Principal.UserID != principal.UserID || identity.Principal.AuthorizationRevision != principal.AuthorizationRevision {
		handler.reject(response, request, policy, principal, http.StatusServiceUnavailable, "identity_unavailable", "reauthorization_context_invalid")
		return false
	}
	decision, err := handler.authorization.Reauthorize(request.Context(), identitysdk.DecisionRequest{
		Identity: identity,
		Access:   identitysdk.AccessRequest{ObjectKey: policy.ExactPermission.Resource, Action: policy.ExactPermission.Action},
		Facts: identitysdk.ResourceFacts{
			"tenant_id": principal.TenantID, "user_id": principal.UserID,
			"authorization_revision": principal.AuthorizationRevision, "endpoint_policy": policy.ID,
		},
	})
	if err != nil || decision.UserID != principal.UserID || decision.ObjectKey != policy.ExactPermission.Resource || decision.Action != policy.ExactPermission.Action ||
		decision.FieldKey != "" || decision.RecordID != "" || decision.AuthorizationRevision != principal.AuthorizationRevision {
		handler.reject(response, request, policy, principal, http.StatusServiceUnavailable, "identity_unavailable", "reauthorization_invalid")
		return false
	}
	if !decision.Allowed {
		handler.reject(response, request, policy, principal, http.StatusForbidden, "permission_denied", "reauthorization_denied")
		return false
	}
	return true
}

func principalFromRequest(request *http.Request, capability string, now time.Time) (domain.Principal, bool) {
	result, principal, ok := authenticatedPrincipalFromRequest(request, now)
	if !ok || !principal.HasPermission(capability) {
		return domain.Principal{}, false
	}
	return result, true
}

func authenticatedPrincipalFromRequest(request *http.Request, now time.Time) (domain.Principal, identitysdk.Principal, bool) {
	principal, ok := identitysdk.PrincipalFromContext(request.Context())
	if !ok || principal.ContractVersion != identitysdk.PrincipalContextContractVersion || !principal.Known || principal.MustChangePassword ||
		principal.Workload != nil || principal.AccessBundle == nil || principal.AccessBundle.Validate(now.UTC()) != nil ||
		string(principal.AccessBundle.Subject.TenantID) != principal.TenantID || string(principal.AccessBundle.Subject.SubjectID) != principal.UserID ||
		string(principal.AccessBundle.AuthorizationRevision) != principal.AuthorizationRevision {
		return domain.Principal{}, identitysdk.Principal{}, false
	}
	result := domain.Principal{TenantID: principal.TenantID, UserID: principal.UserID, AuthorizationRevision: principal.AuthorizationRevision}
	if result.Validate() != nil {
		return domain.Principal{}, identitysdk.Principal{}, false
	}
	return result, principal, true
}

func (handler *Handler) writeResult(response http.ResponseWriter, request *http.Request, policy endpointPolicy, principal domain.Principal, status int, value any, replayed bool, err error) {
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalid), errors.Is(err, monitoringdomain.ErrInvalidExpertLink):
			handler.reject(response, request, policy, principal, http.StatusBadRequest, "invalid_request", "domain_invalid")
		case errors.Is(err, monitoringdomain.ErrNotConfigured):
			handler.reject(response, request, policy, principal, http.StatusServiceUnavailable, "not_configured", "expert_link_not_configured")
		case errors.Is(err, domain.ErrConflict):
			handler.reject(response, request, policy, principal, http.StatusConflict, "conflict", "domain_conflict")
		case errors.Is(err, domain.ErrNotFound):
			handler.reject(response, request, policy, principal, http.StatusNotFound, "not_found", "domain_not_found")
		default:
			handler.reject(response, request, policy, principal, http.StatusServiceUnavailable, "unavailable", "application_unavailable")
		}
		return
	}
	if replayed {
		response.Header().Set("Idempotent-Replay", "true")
	}
	if policy.Kind != protocol.ManagementEndpointWrite {
		handler.record(request.Context(), policy, principal, policy.Audit.SuccessEvent, requestOriginDigest(request))
	}
	writeJSON(response, status, value)
}

func parseExpertLinkRequest(request *http.Request) (monitoringdomain.ExpertLinkRequest, error) {
	if request == nil || request.URL == nil || request.URL.RawQuery == "" {
		return monitoringdomain.ExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	values, err := url.ParseQuery(request.URL.RawQuery)
	if err != nil || len(values) != 4+len(values["trace_id"]) || len(values["trace_id"]) > 1 {
		return monitoringdomain.ExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	for _, name := range []string{"kind", "service", "from_ms", "to_ms"} {
		if len(values[name]) != 1 || values[name][0] == "" {
			return monitoringdomain.ExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
		}
	}
	fromMilliseconds, err := strconv.ParseInt(values.Get("from_ms"), 10, 64)
	if err != nil || fromMilliseconds <= 0 {
		return monitoringdomain.ExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	toMilliseconds, err := strconv.ParseInt(values.Get("to_ms"), 10, 64)
	if err != nil || toMilliseconds <= 0 {
		return monitoringdomain.ExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	value := monitoringdomain.ExpertLinkRequest{
		Kind: monitoringdomain.ExpertLinkKind(values.Get("kind")), TraceID: values.Get("trace_id"),
		Service: values.Get("service"), StartsAt: time.UnixMilli(fromMilliseconds).UTC(), EndsAt: time.UnixMilli(toMilliseconds).UTC(),
	}
	if value.Validate() != nil {
		return monitoringdomain.ExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	return value, nil
}

func parseDiagnosisExpertLinkRequest(request *http.Request) (monitoringdomain.DiagnosisExpertLinkRequest, error) {
	if request == nil || request.URL == nil || request.URL.RawQuery == "" {
		return monitoringdomain.DiagnosisExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	values, err := url.ParseQuery(request.URL.RawQuery)
	if err != nil || len(values) != 2 {
		return monitoringdomain.DiagnosisExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	for _, name := range []string{"kind", "candidate_id"} {
		if len(values[name]) != 1 || values[name][0] == "" {
			return monitoringdomain.DiagnosisExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
		}
	}
	value := monitoringdomain.DiagnosisExpertLinkRequest{
		Kind: monitoringdomain.ExpertLinkKind(values.Get("kind")), CandidateID: values.Get("candidate_id"),
	}
	if value.Validate() != nil {
		return monitoringdomain.DiagnosisExpertLinkRequest{}, monitoringdomain.ErrInvalidExpertLink
	}
	return value, nil
}

func parseCanonicalTimestamp(raw string) (time.Time, error) {
	value, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || value.IsZero() || value.UTC().Format(time.RFC3339Nano) != raw {
		return time.Time{}, domain.ErrInvalid
	}
	return value.UTC(), nil
}

func parseCanonicalMillisecondTimestamp(raw string) (time.Time, error) {
	value, err := time.Parse("2006-01-02T15:04:05.000Z", raw)
	if err != nil || value.IsZero() || value.UTC().Format("2006-01-02T15:04:05.000Z") != raw {
		return time.Time{}, domain.ErrInvalid
	}
	return value.UTC(), nil
}

func parseAlertOccurrenceRequest(request *http.Request) (string, time.Time, error) {
	if request == nil || request.URL == nil || request.URL.RawQuery == "" {
		return "", time.Time{}, domain.ErrInvalid
	}
	values, err := url.ParseQuery(request.URL.RawQuery)
	if err != nil || len(values) != 2 || len(values["alert_fingerprint"]) != 1 || len(values["alert_starts_at"]) != 1 {
		return "", time.Time{}, domain.ErrInvalid
	}
	fingerprint := values.Get("alert_fingerprint")
	if !monitoringdomain.IsAlertFingerprint(fingerprint) {
		return "", time.Time{}, domain.ErrInvalid
	}
	startsAt, err := parseCanonicalTimestamp(values.Get("alert_starts_at"))
	if err != nil {
		return "", time.Time{}, err
	}
	return fingerprint, startsAt, nil
}

func (handler *Handler) reject(response http.ResponseWriter, request *http.Request, policy endpointPolicy, principal domain.Principal, status int, code, reason string) {
	handler.record(request.Context(), policy, principal, reason, requestOriginDigest(request))
	writeError(response, status, code)
}

func (handler *Handler) record(ctx context.Context, policy endpointPolicy, principal domain.Principal, reason, originDigest string) {
	event, err := handler.newSecurityEvent(policy, principal, reason, originDigest)
	if err != nil {
		return
	}
	auditContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	defer cancel()
	_ = handler.security.RecordManagementSecurityEvent(auditContext, event)
}

func (handler *Handler) newSecurityEvent(policy endpointPolicy, principal domain.Principal, reason, originDigest string) (domain.ManagementSecurityEvent, error) {
	eventID := make([]byte, 24)
	if _, err := rand.Read(eventID); err != nil {
		return domain.ManagementSecurityEvent{}, errors.New("generate management audit identifier")
	}
	policyID := policy.ID
	if policyID == "" {
		policyID = "unknown"
	}
	event := domain.ManagementSecurityEvent{
		EventID: hex.EncodeToString(eventID), TenantID: principal.TenantID, UserID: principal.UserID,
		AuthorizationRevision: principal.AuthorizationRevision, EndpointPolicy: policyID,
		Method: managementMethod(policy.Method), Reason: stableReason(reason), OriginDigest: originDigest, OccurredAt: handler.clock.Now().UTC(),
	}
	if event.Validate() != nil {
		return domain.ManagementSecurityEvent{}, errors.New("management audit event is invalid")
	}
	return event, nil
}

func managementMethod(value protocol.ManagementHTTPMethod) domain.ManagementMethod {
	switch value {
	case protocol.ManagementMethodGet:
		return domain.ManagementMethodGet
	case protocol.ManagementMethodPost:
		return domain.ManagementMethodPost
	case protocol.ManagementMethodPut:
		return domain.ManagementMethodPut
	case protocol.ManagementMethodPatch:
		return domain.ManagementMethodPatch
	case protocol.ManagementMethodDelete:
		return domain.ManagementMethodDelete
	case protocol.ManagementHTTPMethod(http.MethodOptions):
		return domain.ManagementMethodOptions
	case protocol.ManagementHTTPMethod(http.MethodHead):
		return domain.ManagementMethodHead
	default:
		return domain.ManagementMethodUnknown
	}
}

func stableReason(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || len(value) > 63 || value[0] < 'a' || value[0] > 'z' {
		return "unknown"
	}
	for _, current := range value {
		if current >= 'a' && current <= 'z' || current >= '0' && current <= '9' || current == '.' || current == '_' || current == '-' {
			continue
		}
		return "unknown"
	}
	return value
}

func (handler *Handler) observeTransportRejection(event managementhttp.RejectionEvent) {
	policy := endpointPolicy{ManagementEndpointSecurityPolicy: protocol.ManagementEndpointSecurityPolicy{ID: event.PolicyID, Method: protocol.ManagementHTTPMethod(event.Method)}}
	principal := domain.Principal{TenantID: event.Principal.TenantID, UserID: event.Principal.UserID, AuthorizationRevision: event.Principal.AuthorizationRevision}
	handler.record(context.Background(), policy, principal, event.Reason, event.OriginDigest)
}

func (handler *Handler) identityError(response http.ResponseWriter, request *http.Request, status int, code string) {
	publicCode := "unauthorized"
	if code == "auth.permission_denied" || code == "auth.password_change_required" {
		status, publicCode = http.StatusForbidden, code
	} else if status >= http.StatusInternalServerError {
		status, publicCode = http.StatusServiceUnavailable, "identity_unavailable"
	}
	if status == http.StatusUnauthorized {
		response.Header().Set("WWW-Authenticate", "Bearer")
	}
	policy, _ := request.Context().Value(policyContextKey{}).(endpointPolicy)
	principal, _, _ := authenticatedPrincipalFromRequest(request, handler.clock.Now())
	handler.record(request.Context(), policy, principal, "identity_rejected", requestOriginDigest(request))
	writeError(response, status, publicCode)
}

func (handler *Handler) requireAccept(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		values := request.Header.Values("Accept")
		if len(values) != 1 || strings.ToLower(strings.TrimSpace(values[0])) != "application/json" {
			policy, _ := request.Context().Value(policyContextKey{}).(endpointPolicy)
			handler.record(request.Context(), policy, domain.Principal{}, "accept_invalid", requestOriginDigest(request))
			writeError(response, http.StatusBadRequest, "invalid_request")
			return
		}
		next.ServeHTTP(response, request)
	})
}

func withPolicy(policy endpointPolicy, next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		next.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), policyContextKey{}, policy)))
	})
}

func writeTransportRejection(response http.ResponseWriter, rejection managementhttp.Rejection) {
	code := "invalid_request"
	if rejection.Status == http.StatusUnauthorized {
		code = "unauthorized"
		response.Header().Set("WWW-Authenticate", "Bearer")
	} else if rejection.Status == http.StatusForbidden {
		code = "origin_forbidden"
	} else if rejection.Status == http.StatusNotFound {
		code = "not_found"
	} else if rejection.Status == http.StatusServiceUnavailable {
		code = "unavailable"
	}
	writeError(response, rejection.Status, code)
}

func writeJSON(response http.ResponseWriter, status int, value any) {
	response.Header().Set("Cache-Control", "no-store")
	httpresponse.WriteJSON(response, status, value)
}

func writeError(response http.ResponseWriter, status int, code string) {
	httpresponse.WriteError(response, nil, httpresponse.Failure{Status: status, Code: "monitoring." + code, Message: code})
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func parseMaintenancePaginationQuery(request *http.Request) (int, int, error) {
	query := request.URL.Query()
	page := 1
	pageSize := 20
	if raw := strings.TrimSpace(query.Get("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return 0, 0, errors.New("page is invalid")
		}
		page = parsed
	}
	if raw := strings.TrimSpace(query.Get("page_size")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			return 0, 0, errors.New("page_size is invalid")
		}
		pageSize = parsed
	}
	return page, pageSize, nil
}

func requestOriginDigest(request *http.Request) string {
	if request == nil {
		return ""
	}
	values := request.Header.Values("Origin")
	if len(values) != 1 || values[0] == "" {
		return ""
	}
	return digest(values[0])
}
