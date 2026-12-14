package operatorstate

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	ErrInvalid  = errors.New("operator state input is invalid")
	ErrConflict = errors.New("operator state conflicts with current state")
	ErrNotFound = errors.New("operator state does not exist")

	identifierPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$`)
	stableKeyPattern        = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,190}$`)
	alertRuleNamePattern    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._:-]{0,190}$`)
	workerIDPattern         = regexp.MustCompile(`^[a-z0-9_-]{1,191}$`)
	alertFingerprintPattern = regexp.MustCompile(`^[a-f0-9]{16}$`)
	originDigestPattern     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type Identifier string

func (value Identifier) IsValid() bool {
	raw := string(value)
	return raw == strings.TrimSpace(raw) && identifierPattern.MatchString(raw)
}

type StableKey string

func (value StableKey) IsValid() bool {
	return stableKeyPattern.MatchString(string(value))
}

type AlertRuleName string

func (value AlertRuleName) IsValid() bool {
	return alertRuleNamePattern.MatchString(string(value))
}

type OperatorText string

func (value OperatorText) IsTrimmedNonEmpty() bool {
	raw := string(value)
	return raw != "" && raw == strings.TrimSpace(raw)
}

func (value OperatorText) HasLengthWithin(minimum, maximum int) bool {
	length := len([]rune(string(value)))
	return length >= minimum && length <= maximum
}

func (value OperatorText) IsSafeContent() bool {
	raw := string(value)
	return !strings.ContainsAny(raw, "<>") && !containsCredentialMaterial(raw)
}

func (value OperatorText) HasDisallowedControlRune() bool {
	for _, current := range string(value) {
		if unicode.IsControl(current) && current != '\n' && current != '\t' {
			return true
		}
	}
	return false
}

func (value OperatorText) IsValid(minimum, maximum int) bool {
	return value.IsTrimmedNonEmpty() &&
		value.HasLengthWithin(minimum, maximum) &&
		value.IsSafeContent() &&
		!value.HasDisallowedControlRune()
}

func validText(value string, minimum, maximum int) bool {
	return OperatorText(value).IsValid(minimum, maximum)
}

type Principal struct {
	TenantID              string
	UserID                string
	AuthorizationRevision string
}

func (value Principal) IsValid() bool {
	return Identifier(value.TenantID).IsValid() &&
		Identifier(value.UserID).IsValid() &&
		Identifier(value.AuthorizationRevision).IsValid()
}

func (value Principal) Validate() error {
	if !value.IsValid() {
		return ErrInvalid
	}
	return nil
}

type IncidentKey struct {
	TenantID         string
	AlertFingerprint string
	AlertStartsAt    time.Time
}

func (value IncidentKey) IsPresent() bool {
	return value.TenantID != "" && value.AlertFingerprint != "" && !value.AlertStartsAt.IsZero()
}

func (value IncidentKey) IsValid() bool {
	return Identifier(value.TenantID).IsValid() &&
		alertFingerprintPattern.MatchString(value.AlertFingerprint) &&
		!value.AlertStartsAt.IsZero()
}

type Acknowledgement struct {
	AcknowledgementID string    `json:"acknowledgement_id"`
	TenantID          string    `json:"-"`
	AlertFingerprint  string    `json:"alert_fingerprint"`
	AlertStartsAt     time.Time `json:"alert_starts_at"`
	Reason            string    `json:"reason"`
	AcknowledgedBy    string    `json:"acknowledged_by"`
	AcknowledgedAt    time.Time `json:"acknowledged_at"`
	Version           uint64    `json:"version"`
}

func NewAcknowledgement(id string, principal Principal, fingerprint string, alertStartsAt time.Time, reason string, now time.Time) (Acknowledgement, error) {
	value := Acknowledgement{
		AcknowledgementID: strings.TrimSpace(id), TenantID: principal.TenantID,
		AlertFingerprint: strings.TrimSpace(fingerprint), AlertStartsAt: alertStartsAt.UTC(), Reason: strings.TrimSpace(reason),
		AcknowledgedBy: principal.UserID, AcknowledgedAt: now.UTC(), Version: 1,
	}
	if principal.Validate() != nil || value.Validate() != nil {
		return Acknowledgement{}, ErrInvalid
	}
	return value, nil
}

func (value Acknowledgement) HasValidIdentity() bool {
	return Identifier(value.AcknowledgementID).IsValid() &&
		Identifier(value.TenantID).IsValid() &&
		Identifier(value.AcknowledgedBy).IsValid()
}

func (value Acknowledgement) HasValidAlertOccurrence() bool {
	return alertFingerprintPattern.MatchString(value.AlertFingerprint) && !value.AlertStartsAt.IsZero()
}

func (value Acknowledgement) HasValidMetadata() bool {
	return OperatorText(value.Reason).IsValid(1, 512) && !value.AcknowledgedAt.IsZero() && value.Version > 0
}

func (value Acknowledgement) BelongsToIncident(tenantID, alertFingerprint string, alertStartsAt time.Time) bool {
	return value.TenantID == tenantID && value.AlertFingerprint == alertFingerprint && value.AlertStartsAt.Equal(alertStartsAt)
}

func (value Acknowledgement) Validate() error {
	if !value.HasValidIdentity() || !value.HasValidAlertOccurrence() || !value.HasValidMetadata() {
		return ErrInvalid
	}
	return nil
}

type OperatorNote struct {
	NoteID           string    `json:"note_id"`
	TenantID         string    `json:"-"`
	AlertFingerprint string    `json:"alert_fingerprint"`
	AlertStartsAt    time.Time `json:"alert_starts_at"`
	Body             string    `json:"body"`
	CreatedBy        string    `json:"created_by"`
	CreatedAt        time.Time `json:"created_at"`
}

func NewOperatorNote(id string, principal Principal, alertFingerprint string, alertStartsAt time.Time, body string, now time.Time) (OperatorNote, error) {
	value := OperatorNote{
		NoteID: strings.TrimSpace(id), TenantID: principal.TenantID, AlertFingerprint: strings.TrimSpace(alertFingerprint),
		AlertStartsAt: alertStartsAt.UTC(), Body: strings.TrimSpace(body), CreatedBy: principal.UserID, CreatedAt: now.UTC(),
	}
	if principal.Validate() != nil || value.Validate() != nil {
		return OperatorNote{}, ErrInvalid
	}
	return value, nil
}

func (value OperatorNote) HasValidIdentity() bool {
	return Identifier(value.NoteID).IsValid() &&
		Identifier(value.TenantID).IsValid() &&
		Identifier(value.CreatedBy).IsValid()
}

func (value OperatorNote) HasValidAlertOccurrence() bool {
	return alertFingerprintPattern.MatchString(value.AlertFingerprint) && !value.AlertStartsAt.IsZero()
}

func (value OperatorNote) HasValidContent() bool {
	return OperatorText(value.Body).IsValid(1, 2000) && !value.CreatedAt.IsZero()
}

func (value OperatorNote) BelongsToIncident(tenantID, alertFingerprint string, alertStartsAt time.Time) bool {
	return value.TenantID == tenantID && value.AlertFingerprint == alertFingerprint && value.AlertStartsAt.Equal(alertStartsAt)
}

func (value OperatorNote) Validate() error {
	if !value.HasValidIdentity() || !value.HasValidAlertOccurrence() || !value.HasValidContent() {
		return ErrInvalid
	}
	return nil
}

type IncidentTimeline struct {
	Acknowledgement *Acknowledgement `json:"acknowledgement,omitempty"`
	Notes           []OperatorNote   `json:"notes"`
}

func (value IncidentTimeline) Validate(tenantID, alertFingerprint string, alertStartsAt time.Time) error {
	key := IncidentKey{TenantID: tenantID, AlertFingerprint: alertFingerprint, AlertStartsAt: alertStartsAt}
	if !key.IsValid() || len(value.Notes) > 100 {
		return ErrInvalid
	}
	if value.Acknowledgement != nil && (value.Acknowledgement.Validate() != nil || !value.Acknowledgement.BelongsToIncident(tenantID, alertFingerprint, alertStartsAt)) {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(value.Notes))
	for index, note := range value.Notes {
		if note.Validate() != nil || !note.BelongsToIncident(tenantID, alertFingerprint, alertStartsAt) {
			return ErrInvalid
		}
		if _, duplicate := seen[note.NoteID]; duplicate {
			return ErrInvalid
		}
		seen[note.NoteID] = struct{}{}
		if index > 0 && note.CreatedAt.After(value.Notes[index-1].CreatedAt) {
			return ErrInvalid
		}
	}
	return nil
}

type MaintenanceStatus string

const (
	MaintenanceScheduled MaintenanceStatus = "scheduled"
	MaintenanceActive    MaintenanceStatus = "active"
	MaintenanceEnded     MaintenanceStatus = "ended"
	MaintenanceCancelled MaintenanceStatus = "cancelled"
)

type SilenceSyncState string

const (
	SilenceSyncPending    SilenceSyncState = "pending"
	SilenceSyncDelivering SilenceSyncState = "delivering"
	SilenceSyncRetry      SilenceSyncState = "retry"
	SilenceSyncApplied    SilenceSyncState = "applied"
)

type MaintenanceWindow struct {
	WindowID       string            `json:"window_id"`
	TenantID       string            `json:"-"`
	Owner          string            `json:"owner"`
	ServiceName    string            `json:"service_name,omitempty"`
	AlertName      string            `json:"alert_name,omitempty"`
	Reason         string            `json:"reason"`
	StartsAt       time.Time         `json:"starts_at"`
	EndsAt         time.Time         `json:"ends_at"`
	CreatedBy      string            `json:"created_by"`
	CreatedAt      time.Time         `json:"created_at"`
	CancelledAt    *time.Time        `json:"cancelled_at,omitempty"`
	Status         MaintenanceStatus `json:"status"`
	Version        uint64            `json:"version"`
	SilenceState   SilenceSyncState  `json:"silence_state"`
	SyncAttempt    uint64            `json:"sync_attempt"`
	SyncErrorCode  string            `json:"sync_error_code,omitempty"`
	AlertmanagerID string            `json:"-"`
}

func NewMaintenanceWindow(
	id string,
	principal Principal,
	owner string,
	serviceName string,
	alertName string,
	reason string,
	startsAt time.Time,
	endsAt time.Time,
	now time.Time,
) (MaintenanceWindow, error) {
	value := MaintenanceWindow{
		WindowID: strings.TrimSpace(id), TenantID: principal.TenantID, Owner: strings.TrimSpace(owner),
		ServiceName: strings.TrimSpace(serviceName), AlertName: strings.TrimSpace(alertName), Reason: strings.TrimSpace(reason),
		StartsAt: startsAt.UTC(), EndsAt: endsAt.UTC(), CreatedBy: principal.UserID, CreatedAt: now.UTC(),
		Status: MaintenanceScheduled, Version: 1, SilenceState: SilenceSyncPending,
	}
	if !value.StartsAt.After(value.CreatedAt.Add(-time.Minute)) || !value.EndsAt.After(value.StartsAt) || value.EndsAt.Sub(value.StartsAt) > 30*24*time.Hour {
		return MaintenanceWindow{}, ErrInvalid
	}
	if !value.StartsAt.After(value.CreatedAt) {
		value.Status = MaintenanceActive
	}
	if principal.Validate() != nil || value.Validate() != nil {
		return MaintenanceWindow{}, ErrInvalid
	}
	return value, nil
}

func (value MaintenanceWindow) HasValidIdentity() bool {
	return Identifier(value.WindowID).IsValid() &&
		Identifier(value.TenantID).IsValid() &&
		Identifier(value.CreatedBy).IsValid()
}

func (value MaintenanceWindow) HasValidOptionalService() bool {
	return value.ServiceName == "" || StableKey(value.ServiceName).IsValid()
}

func (value MaintenanceWindow) HasValidOptionalAlertName() bool {
	return value.AlertName == "" || AlertRuleName(value.AlertName).IsValid()
}

func (value MaintenanceWindow) HasValidTargetScope() bool {
	return StableKey(value.Owner).IsValid() && value.HasValidOptionalService() && value.HasValidOptionalAlertName()
}

func (value MaintenanceWindow) HasValidCreation() bool {
	return OperatorText(value.Reason).IsValid(1, 512) && !value.CreatedAt.IsZero() && value.Version > 0
}

func (value MaintenanceWindow) HasValidTimeWindow() bool {
	return !value.StartsAt.IsZero() && !value.EndsAt.IsZero() && value.EndsAt.After(value.StartsAt)
}

func (value MaintenanceWindow) HasValidSyncErrorCode() bool {
	return value.SyncErrorCode == "" || StableKey(value.SyncErrorCode).IsValid()
}

func (value MaintenanceWindow) HasValidAlertmanagerID() bool {
	return value.AlertmanagerID == "" || Identifier(value.AlertmanagerID).IsValid()
}

func (value MaintenanceWindow) HasValidSyncMetadata() bool {
	return value.HasValidSyncErrorCode() && value.HasValidAlertmanagerID()
}

func (value MaintenanceWindow) IsTerminal() bool {
	return value.Status == MaintenanceCancelled || value.Status == MaintenanceEnded
}

func (value MaintenanceWindow) CanCancelAt(now time.Time, expectedVersion uint64) bool {
	return value.Validate() == nil && value.Version == expectedVersion && !value.IsTerminal() && !now.Before(value.CreatedAt)
}

func (value MaintenanceWindow) Validate() error {
	if !value.HasValidIdentity() || !value.HasValidTargetScope() || !value.HasValidCreation() || !value.HasValidTimeWindow() {
		return ErrInvalid
	}
	switch value.Status {
	case MaintenanceScheduled, MaintenanceActive, MaintenanceEnded:
		if value.CancelledAt != nil {
			return ErrInvalid
		}
	case MaintenanceCancelled:
		if value.CancelledAt == nil || value.CancelledAt.Before(value.CreatedAt) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	switch value.SilenceState {
	case SilenceSyncPending, SilenceSyncDelivering, SilenceSyncRetry, SilenceSyncApplied:
	default:
		return ErrInvalid
	}
	if !value.HasValidSyncMetadata() {
		return ErrInvalid
	}
	return nil
}

func (value MaintenanceWindow) Cancel(now time.Time, expectedVersion uint64) (MaintenanceWindow, error) {
	now = now.UTC()
	if !value.CanCancelAt(now, expectedVersion) {
		return MaintenanceWindow{}, ErrConflict
	}
	value.Status = MaintenanceCancelled
	value.CancelledAt = &now
	value.Version++
	value.SilenceState = SilenceSyncPending
	value.SyncErrorCode = ""
	return value, nil
}

type MaintenanceCancellationTarget struct {
	WindowID        string
	ExpectedVersion uint64
	IdempotencyKey  string
}

func (value MaintenanceCancellationTarget) IsPresent() bool {
	return value.WindowID != "" && value.ExpectedVersion != 0 && value.IdempotencyKey != ""
}

type SilenceSyncConfig struct {
	WorkerID      string
	Lease         time.Duration
	Limit         int
	RetryBase     time.Duration
	MaxRetryDelay time.Duration
}

func (value SilenceSyncConfig) HasValidWorkerID() bool {
	return workerIDPattern.MatchString(value.WorkerID)
}

func (value SilenceSyncConfig) HasValidLeaseWindow() bool {
	return value.Lease >= 5*time.Second && value.Lease <= 5*time.Minute
}

func (value SilenceSyncConfig) HasValidBatchLimit() bool {
	return value.Limit >= 1 && value.Limit <= 100
}

func (value SilenceSyncConfig) HasValidRetryBounds() bool {
	return value.RetryBase >= time.Second && value.MaxRetryDelay >= value.RetryBase && value.MaxRetryDelay <= 24*time.Hour
}

func (value SilenceSyncConfig) IsValid() bool {
	return value.HasValidWorkerID() && value.HasValidLeaseWindow() && value.HasValidBatchLimit() && value.HasValidRetryBounds()
}

func (value SilenceSyncConfig) Validate() error {
	if !value.IsValid() {
		return ErrInvalid
	}
	return nil
}

type SilenceDesiredState string

const (
	SilenceDesiredActive    SilenceDesiredState = "active"
	SilenceDesiredCancelled SilenceDesiredState = "cancelled"
)

type SilenceSyncWork struct {
	Window       MaintenanceWindow
	DesiredState SilenceDesiredState
	Attempt      uint64
}

func (value SilenceSyncWork) Validate() error {
	if value.Window.Validate() != nil || value.Attempt == 0 {
		return ErrInvalid
	}
	switch value.DesiredState {
	case SilenceDesiredActive:
		if value.Window.Status == MaintenanceCancelled {
			return ErrInvalid
		}
	case SilenceDesiredCancelled:
		if value.Window.Status != MaintenanceCancelled {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
