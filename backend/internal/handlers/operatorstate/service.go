package operatorstate

import (
	"context"
	"errors"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
)

type AcknowledgeCapabilities interface {
	ReplayAcknowledgement(context.Context, domain.Principal, string, string, time.Time, string) (domain.Acknowledgement, bool, error)
	PutAcknowledgement(context.Context, domain.Acknowledgement, string, domain.ManagementSecurityEvent) (domain.Acknowledgement, bool, error)
	IsActiveOccurrence(context.Context, string, string, time.Time) (bool, error)
	NewID(string) (string, error)
	Now() time.Time
}

type AppendNoteCapabilities interface {
	ReplayNote(context.Context, domain.Principal, string, string, time.Time, string) (domain.OperatorNote, bool, error)
	AppendNote(context.Context, domain.OperatorNote, string, domain.ManagementSecurityEvent) (domain.OperatorNote, bool, error)
	IsActiveOccurrence(context.Context, string, string, time.Time) (bool, error)
	NewID(string) (string, error)
	Now() time.Time
}

type ReadIncidentTimelineCapabilities interface {
	ReadIncidentTimeline(context.Context, string, string, time.Time) (domain.IncidentTimeline, error)
}

type CreateMaintenanceWindowCapabilities interface {
	PutMaintenanceWindow(context.Context, domain.MaintenanceWindow, string, domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error)
	NewID(string) (string, error)
	Now() time.Time
}

type CancelMaintenanceWindowCapabilities interface {
	CancelMaintenanceWindow(context.Context, domain.Principal, string, uint64, string, time.Time, domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error)
	Now() time.Time
}

type AcknowledgeInput struct {
	Principal        domain.Principal
	AlertFingerprint string
	AlertStartsAt    time.Time
	Reason           string
	IdempotencyKey   string
	SuccessAudit     domain.ManagementSecurityEvent
}

type AppendNoteInput struct {
	Principal        domain.Principal
	AlertFingerprint string
	AlertStartsAt    time.Time
	Body             string
	IdempotencyKey   string
	SuccessAudit     domain.ManagementSecurityEvent
}

func AppendNote(ctx context.Context, capabilities AppendNoteCapabilities, input AppendNoteInput) (domain.OperatorNote, bool, error) {
	if ctx == nil || capabilities == nil || !input.Principal.IsValid() || input.IdempotencyKey == "" ||
		!input.SuccessAudit.MatchesMutation(input.Principal, domain.ManagementPolicyIncidentNote, domain.ManagementAuditIncidentNoteSucceeded) {
		return domain.OperatorNote{}, false, domain.ErrInvalid
	}
	if replayed, found, err := capabilities.ReplayNote(ctx, input.Principal, input.IdempotencyKey, input.AlertFingerprint, input.AlertStartsAt, input.Body); err != nil || found {
		return replayed, found, err
	}
	active, err := capabilities.IsActiveOccurrence(ctx, input.Principal.TenantID, input.AlertFingerprint, input.AlertStartsAt)
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	if !active {
		return domain.OperatorNote{}, false, domain.ErrConflict
	}
	id, err := capabilities.NewID("note")
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	value, err := domain.NewOperatorNote(id, input.Principal, input.AlertFingerprint, input.AlertStartsAt, input.Body, capabilities.Now())
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	return capabilities.AppendNote(ctx, value, input.IdempotencyKey, input.SuccessAudit)
}

func ReadIncidentTimeline(ctx context.Context, capabilities ReadIncidentTimelineCapabilities, tenantID, alertFingerprint string, alertStartsAt time.Time) (domain.IncidentTimeline, error) {
	key := domain.IncidentKey{TenantID: tenantID, AlertFingerprint: alertFingerprint, AlertStartsAt: alertStartsAt}
	if ctx == nil || capabilities == nil || !key.IsPresent() {
		return domain.IncidentTimeline{}, domain.ErrInvalid
	}
	return capabilities.ReadIncidentTimeline(ctx, tenantID, alertFingerprint, alertStartsAt)
}

func Acknowledge(ctx context.Context, capabilities AcknowledgeCapabilities, input AcknowledgeInput) (domain.Acknowledgement, bool, error) {
	if ctx == nil || capabilities == nil || !input.Principal.IsValid() || input.IdempotencyKey == "" ||
		!input.SuccessAudit.MatchesMutation(input.Principal, domain.ManagementPolicyAlertAcknowledge, domain.ManagementAuditAlertAcknowledgeSucceeded) {
		return domain.Acknowledgement{}, false, domain.ErrInvalid
	}
	if replayed, found, err := capabilities.ReplayAcknowledgement(ctx, input.Principal, input.IdempotencyKey, input.AlertFingerprint, input.AlertStartsAt, input.Reason); err != nil || found {
		return replayed, found, err
	}
	firing, err := capabilities.IsActiveOccurrence(ctx, input.Principal.TenantID, input.AlertFingerprint, input.AlertStartsAt)
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	if !firing {
		return domain.Acknowledgement{}, false, domain.ErrConflict
	}
	id, err := capabilities.NewID("ack")
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	value, err := domain.NewAcknowledgement(id, input.Principal, input.AlertFingerprint, input.AlertStartsAt, input.Reason, capabilities.Now())
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	return capabilities.PutAcknowledgement(ctx, value, input.IdempotencyKey, input.SuccessAudit)
}

type MaintenanceInput struct {
	Principal      domain.Principal
	Owner          string
	ServiceName    string
	AlertName      string
	Reason         string
	StartsAt       time.Time
	EndsAt         time.Time
	IdempotencyKey string
	SuccessAudit   domain.ManagementSecurityEvent
}

func CreateMaintenanceWindow(ctx context.Context, capabilities CreateMaintenanceWindowCapabilities, input MaintenanceInput) (domain.MaintenanceWindow, bool, error) {
	if ctx == nil || capabilities == nil || !input.Principal.IsValid() || input.IdempotencyKey == "" ||
		!input.SuccessAudit.MatchesMutation(input.Principal, domain.ManagementPolicyMaintenanceCreate, domain.ManagementAuditMaintenanceCreateSucceeded) {
		return domain.MaintenanceWindow{}, false, domain.ErrInvalid
	}
	id, err := capabilities.NewID("maintenance")
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	value, err := domain.NewMaintenanceWindow(id, input.Principal, input.Owner, input.ServiceName, input.AlertName, input.Reason, input.StartsAt, input.EndsAt, capabilities.Now())
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	return capabilities.PutMaintenanceWindow(ctx, value, input.IdempotencyKey, input.SuccessAudit)
}

func CancelMaintenanceWindow(ctx context.Context, capabilities CancelMaintenanceWindowCapabilities, principal domain.Principal, windowID string, expectedVersion uint64, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error) {
	target := domain.MaintenanceCancellationTarget{WindowID: windowID, ExpectedVersion: expectedVersion, IdempotencyKey: idempotencyKey}
	if ctx == nil || capabilities == nil || !principal.IsValid() || !target.IsPresent() ||
		!successAudit.MatchesMutation(principal, domain.ManagementPolicyMaintenanceCancel, domain.ManagementAuditMaintenanceCancelSucceeded) {
		return domain.MaintenanceWindow{}, false, domain.ErrInvalid
	}
	return capabilities.CancelMaintenanceWindow(ctx, principal, windowID, expectedVersion, idempotencyKey, capabilities.Now(), successAudit)
}

func IsStableError(err error) bool {
	return errors.Is(err, domain.ErrInvalid) || errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrNotFound)
}
