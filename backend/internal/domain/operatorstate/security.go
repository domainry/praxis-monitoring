package operatorstate

import "time"

type ManagementMethod string

const (
	ManagementMethodUnknown ManagementMethod = "unknown"
	ManagementMethodGet     ManagementMethod = "get"
	ManagementMethodPost    ManagementMethod = "post"
	ManagementMethodPut     ManagementMethod = "put"
	ManagementMethodPatch   ManagementMethod = "patch"
	ManagementMethodDelete  ManagementMethod = "delete"
	ManagementMethodOptions ManagementMethod = "options"
	ManagementMethodHead    ManagementMethod = "head"

	ManagementPolicyAlertAcknowledge  = "monitoring.alert.acknowledge"
	ManagementPolicyIncidentNote      = "monitoring.incident.note"
	ManagementPolicyMaintenanceCreate = "monitoring.maintenance.create"
	ManagementPolicyMaintenanceCancel = "monitoring.maintenance.cancel"

	ManagementAuditAlertAcknowledgeSucceeded  = ManagementPolicyAlertAcknowledge + ".succeeded"
	ManagementAuditIncidentNoteSucceeded      = ManagementPolicyIncidentNote + ".succeeded"
	ManagementAuditMaintenanceCreateSucceeded = ManagementPolicyMaintenanceCreate + ".succeeded"
	ManagementAuditMaintenanceCancelSucceeded = ManagementPolicyMaintenanceCancel + ".succeeded"
)

func (value ManagementMethod) String() string { return string(value) }

func (value ManagementMethod) Valid() bool {
	switch value {
	case ManagementMethodUnknown, ManagementMethodGet, ManagementMethodPost, ManagementMethodPut,
		ManagementMethodPatch, ManagementMethodDelete, ManagementMethodOptions, ManagementMethodHead:
		return true
	default:
		return false
	}
}

type ManagementRateLimitRequest struct {
	TenantID       string
	UserID         string
	EndpointPolicy string
	Maximum        uint64
	Window         time.Duration
	Now            time.Time
}

func (value ManagementRateLimitRequest) HasValidScope() bool {
	return Identifier(value.TenantID).IsValid() &&
		Identifier(value.UserID).IsValid() &&
		Identifier(value.EndpointPolicy).IsValid()
}

func (value ManagementRateLimitRequest) HasValidQuota() bool {
	return value.Maximum > 0 && value.Maximum <= 10_000
}

func (value ManagementRateLimitRequest) HasValidWindow() bool {
	return value.Window >= time.Second && value.Window <= time.Hour && !value.Now.IsZero()
}

func (value ManagementRateLimitRequest) Validate() error {
	if !value.HasValidScope() || !value.HasValidQuota() || !value.HasValidWindow() {
		return ErrInvalid
	}
	return nil
}

type ManagementRateLimitDecision struct {
	Allowed    bool
	RetryAfter time.Duration
}

type ManagementSecurityEvent struct {
	EventID               string
	TenantID              string
	UserID                string
	AuthorizationRevision string
	EndpointPolicy        string
	Method                ManagementMethod
	Reason                string
	OriginDigest          string
	OccurredAt            time.Time
}

func (value ManagementSecurityEvent) HasValidCoreFields() bool {
	return Identifier(value.EventID).IsValid() &&
		Identifier(value.EndpointPolicy).IsValid() &&
		value.Method.Valid() &&
		StableKey(value.Reason).IsValid() &&
		!value.OccurredAt.IsZero()
}

func (value ManagementSecurityEvent) IsAnonymous() bool {
	return value.TenantID == "" && value.UserID == "" && value.AuthorizationRevision == ""
}

func (value ManagementSecurityEvent) IsAuthenticated() bool {
	return Identifier(value.TenantID).IsValid() &&
		Identifier(value.UserID).IsValid() &&
		Identifier(value.AuthorizationRevision).IsValid()
}

func (value ManagementSecurityEvent) HasValidOriginDigest() bool {
	return value.OriginDigest == "" || originDigestPattern.MatchString(value.OriginDigest)
}

func (value ManagementSecurityEvent) MatchesPrincipal(principal Principal) bool {
	return value.TenantID == principal.TenantID &&
		value.UserID == principal.UserID &&
		value.AuthorizationRevision == principal.AuthorizationRevision
}

func (value ManagementSecurityEvent) MatchesAction(endpointPolicy, successEvent string) bool {
	return value.EndpointPolicy == endpointPolicy &&
		value.Method == ManagementMethodPost &&
		value.Reason == successEvent
}

func (value ManagementSecurityEvent) Validate() error {
	if !value.HasValidCoreFields() || (!value.IsAnonymous() && !value.IsAuthenticated()) || !value.HasValidOriginDigest() {
		return ErrInvalid
	}
	return nil
}

func (value ManagementSecurityEvent) MatchesMutation(principal Principal, endpointPolicy, successEvent string) bool {
	return value.Validate() == nil &&
		principal.IsValid() &&
		value.MatchesPrincipal(principal) &&
		value.MatchesAction(endpointPolicy, successEvent)
}
