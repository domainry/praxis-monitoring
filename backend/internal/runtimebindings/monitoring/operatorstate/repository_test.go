package operatorstate

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/domainry/praxis-monitoring/internal/composition/databasehost"
	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
)

func TestIncidentTimelineIsTenantAndOccurrenceScoped(t *testing.T) {
	ctx := context.Background()
	host, err := databasehost.Open(ctx, databasehost.Config{Driver: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "monitoring.db")})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = host.Close() })
	repository, err := New(host.Database(), host.Profile(), host.Renderer())
	if err != nil {
		t.Fatalf("create repository: %v", err)
	}
	if err = repository.Prepare(ctx); err != nil {
		t.Fatalf("prepare repository: %v", err)
	}

	principal := domain.Principal{TenantID: "tenant-a", UserID: "user-a", AuthorizationRevision: "revision-a"}
	fingerprint := "0123456789abcdef"
	firstStartsAt := time.Date(2026, time.December, 11, 1, 2, 3, 456789000, time.UTC)
	secondStartsAt := firstStartsAt.Add(time.Hour)
	firstAcknowledgement, err := domain.NewAcknowledgement("ack-first", principal, fingerprint, firstStartsAt, "Investigating first occurrence", firstStartsAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("create first acknowledgement: %v", err)
	}
	secondAcknowledgement, err := domain.NewAcknowledgement("ack-second", principal, fingerprint, secondStartsAt, "Investigating second occurrence", secondStartsAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("create second acknowledgement: %v", err)
	}
	if _, _, err = repository.PutAcknowledgement(ctx, firstAcknowledgement, "ack-key-first", mutationAudit("audit-ack-first", principal, domain.ManagementPolicyAlertAcknowledge, domain.ManagementAuditAlertAcknowledgeSucceeded, firstAcknowledgement.AcknowledgedAt)); err != nil {
		t.Fatalf("store first acknowledgement: %v", err)
	}
	if _, _, err = repository.PutAcknowledgement(ctx, secondAcknowledgement, "ack-key-second", mutationAudit("audit-ack-second", principal, domain.ManagementPolicyAlertAcknowledge, domain.ManagementAuditAlertAcknowledgeSucceeded, secondAcknowledgement.AcknowledgedAt)); err != nil {
		t.Fatalf("store second acknowledgement: %v", err)
	}

	firstNote, err := domain.NewOperatorNote("note-first", principal, fingerprint, firstStartsAt, "First occurrence evidence", firstStartsAt.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("create first note: %v", err)
	}
	secondNote, err := domain.NewOperatorNote("note-second", principal, fingerprint, secondStartsAt, "Second occurrence evidence", secondStartsAt.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("create second note: %v", err)
	}
	if _, _, err = repository.AppendNote(ctx, firstNote, "note-key-first", mutationAudit("audit-note-first", principal, domain.ManagementPolicyIncidentNote, domain.ManagementAuditIncidentNoteSucceeded, firstNote.CreatedAt)); err != nil {
		t.Fatalf("store first note: %v", err)
	}
	if _, _, err = repository.AppendNote(ctx, secondNote, "note-key-second", mutationAudit("audit-note-second", principal, domain.ManagementPolicyIncidentNote, domain.ManagementAuditIncidentNoteSucceeded, secondNote.CreatedAt)); err != nil {
		t.Fatalf("store second note: %v", err)
	}

	firstTimeline, err := repository.ReadIncidentTimeline(ctx, principal.TenantID, fingerprint, firstStartsAt)
	if err != nil {
		t.Fatalf("read first timeline: %v", err)
	}
	if firstTimeline.Acknowledgement == nil || firstTimeline.Acknowledgement.AcknowledgementID != "ack-first" || len(firstTimeline.Notes) != 1 || firstTimeline.Notes[0].NoteID != "note-first" {
		t.Fatalf("first occurrence timeline crossed a boundary: %#v", firstTimeline)
	}
	secondTimeline, err := repository.ReadIncidentTimeline(ctx, principal.TenantID, fingerprint, secondStartsAt)
	if err != nil {
		t.Fatalf("read second timeline: %v", err)
	}
	if secondTimeline.Acknowledgement == nil || secondTimeline.Acknowledgement.AcknowledgementID != "ack-second" || len(secondTimeline.Notes) != 1 || secondTimeline.Notes[0].NoteID != "note-second" {
		t.Fatalf("second occurrence timeline crossed a boundary: %#v", secondTimeline)
	}
	otherTenant, err := repository.ReadIncidentTimeline(ctx, "tenant-b", fingerprint, firstStartsAt)
	if err != nil {
		t.Fatalf("read other tenant timeline: %v", err)
	}
	if otherTenant.Acknowledgement != nil || len(otherTenant.Notes) != 0 {
		t.Fatalf("other tenant observed operator state: %#v", otherTenant)
	}

	if _, found, err := repository.ReplayAcknowledgement(ctx, principal, "ack-key-first", fingerprint, firstStartsAt, firstAcknowledgement.Reason); err != nil || !found {
		t.Fatalf("replay exact acknowledgement: found=%t err=%v", found, err)
	}
	if _, _, err = repository.ReplayAcknowledgement(ctx, principal, "ack-key-first", fingerprint, secondStartsAt, firstAcknowledgement.Reason); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("changed occurrence did not conflict: %v", err)
	}
	changedAuthorization := principal
	changedAuthorization.AuthorizationRevision = "revision-b"
	if _, _, err = repository.ReplayAcknowledgement(ctx, changedAuthorization, "ack-key-first", fingerprint, firstStartsAt, firstAcknowledgement.Reason); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("idempotency receipt replayed after authorization revision changed: %v", err)
	}
	var auditCount int
	if err = host.Database().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+securityEventTable).Scan(&auditCount); err != nil || auditCount != 4 {
		t.Fatalf("successful mutations and audits did not commit together: count=%d err=%v", auditCount, err)
	}
}

func TestAcknowledgementRollsBackWhenSuccessAuditCannotCommit(t *testing.T) {
	ctx := context.Background()
	host, err := databasehost.Open(ctx, databasehost.Config{Driver: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "monitoring.db")})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = host.Close() })
	repository, err := New(host.Database(), host.Profile(), host.Renderer())
	if err != nil {
		t.Fatalf("create repository: %v", err)
	}
	if err = repository.Prepare(ctx); err != nil {
		t.Fatalf("prepare repository: %v", err)
	}

	principal := domain.Principal{TenantID: "tenant-a", UserID: "user-a", AuthorizationRevision: "revision-a"}
	now := time.Date(2026, time.December, 11, 1, 2, 3, 0, time.UTC)
	audit := mutationAudit("audit-conflict", principal, domain.ManagementPolicyAlertAcknowledge, domain.ManagementAuditAlertAcknowledgeSucceeded, now)
	if err = repository.RecordManagementSecurityEvent(ctx, audit); err != nil {
		t.Fatalf("seed conflicting audit: %v", err)
	}
	value, err := domain.NewAcknowledgement("ack-rollback", principal, "0123456789abcdef", now, "Investigating", now)
	if err != nil {
		t.Fatalf("create acknowledgement: %v", err)
	}
	if _, _, err = repository.PutAcknowledgement(ctx, value, "ack-key-rollback", audit); err == nil {
		t.Fatal("acknowledgement committed without a unique success audit")
	}
	var acknowledgementCount, receiptCount int
	if err = host.Database().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+acknowledgementTable).Scan(&acknowledgementCount); err != nil {
		t.Fatalf("count acknowledgements: %v", err)
	}
	if err = host.Database().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+receiptTable).Scan(&receiptCount); err != nil {
		t.Fatalf("count receipts: %v", err)
	}
	if acknowledgementCount != 0 || receiptCount != 0 {
		t.Fatalf("business state escaped the failed audit transaction: acknowledgements=%d receipts=%d", acknowledgementCount, receiptCount)
	}
}

func mutationAudit(id string, principal domain.Principal, endpointPolicy, reason string, occurredAt time.Time) domain.ManagementSecurityEvent {
	return domain.ManagementSecurityEvent{
		EventID:               id,
		TenantID:              principal.TenantID,
		UserID:                principal.UserID,
		AuthorizationRevision: principal.AuthorizationRevision,
		EndpointPolicy:        endpointPolicy,
		Method:                domain.ManagementMethodPost,
		Reason:                reason,
		OccurredAt:            occurredAt,
	}
}
