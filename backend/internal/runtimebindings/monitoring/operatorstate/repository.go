package operatorstate

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	ormdialect "github.com/domainry/domainry-orm/dialect"
	ormdriver "github.com/domainry/domainry-orm/driver"
	"github.com/domainry/domainry-orm/query"
	"github.com/domainry/domainry-orm/schema"
	"github.com/domainry/domainry-orm/sqlhost"
	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
)

const (
	acknowledgementTable   = "praxis_monitoring_acknowledgements"
	noteTable              = "praxis_monitoring_operator_notes"
	maintenanceTable       = "praxis_monitoring_maintenance_windows"
	receiptTable           = "praxis_monitoring_idempotency_receipts"
	rateLimitTable         = "praxis_monitoring_management_rate_limits"
	securityEventTable     = "praxis_monitoring_security_events"
	silenceSyncTable       = "praxis_monitoring_silence_sync"
	silenceStatePending    = "pending"
	silenceStateDelivering = "delivering"
	silenceStateRetry      = "retry"
	silenceStateApplied    = "applied"
	rateLimitAttempts      = 8
)

var ErrRepositoryUnavailable = errors.New("operator state repository is unavailable")

type Repository struct {
	database *sql.DB
	profile  ormdriver.Profile
	renderer ormdialect.Renderer
}

type statementExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (repository *Repository) PrepareSilenceSync(ctx context.Context) error {
	if repository == nil || ctx == nil {
		return ErrRepositoryUnavailable
	}
	builders := []interface{ Build() (string, []any, error) }{
		schema.NewTable(repository.renderer, silenceSyncTable).IfNotExists().Columns(
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("window_id", schema.TextKey(191)).NotNull(),
			schema.Column("desired_state", schema.TextKey(32)).NotNull(),
			schema.Column("delivery_state", schema.TextKey(32)).NotNull(),
			schema.Column("delivery_attempt", schema.BigInt()).NotNull(),
			schema.Column("available_at_ms", schema.BigInt()).NotNull(),
			schema.Column("lease_owner", schema.TextKey(191)).NotNull(),
			schema.Column("lease_until_ms", schema.BigInt()).NotNull(),
			schema.Column("last_error_code", schema.TextKey(191)).NotNull(),
			schema.Column("external_id", schema.TextKey(191)).NotNull(),
			schema.Column("created_at_ms", schema.BigInt()).NotNull(),
			schema.Column("updated_at_ms", schema.BigInt()).NotNull(),
		).PrimaryKey("tenant_id", "window_id"),
		schema.NewIndex(repository.renderer, "idx_monitoring_silence_sync_delivery", silenceSyncTable).
			IfNotExists().Columns("delivery_state", "available_at_ms", "lease_until_ms", "created_at_ms"),
	}
	for _, builder := range builders {
		statement, arguments, err := builder.Build()
		if err != nil {
			return errors.New("build silence sync schema")
		}
		if _, err = repository.database.ExecContext(ctx, statement, arguments...); err != nil {
			return errors.New("prepare silence sync schema")
		}
	}
	return nil
}

func New(database *sql.DB, profile ormdriver.Profile, renderer ormdialect.Renderer) (*Repository, error) {
	if database == nil || profile == nil {
		return nil, errors.New("operator state repository dependencies are required")
	}
	return &Repository{database: database, profile: profile, renderer: renderer}, nil
}

func (repository *Repository) Prepare(ctx context.Context) error {
	if repository == nil || ctx == nil {
		return ErrRepositoryUnavailable
	}
	statements := []interface{ Build() (string, []any, error) }{
		schema.NewTable(repository.renderer, acknowledgementTable).IfNotExists().Columns(
			schema.Column("acknowledgement_id", schema.TextKey(191)).NotNull(),
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("alert_fingerprint", schema.TextKey(64)).NotNull(),
			schema.Column("alert_starts_at", schema.TextKey(40)).NotNull(),
			schema.Column("reason", schema.Text()).NotNull(),
			schema.Column("acknowledged_by", schema.TextKey(191)).NotNull(),
			schema.Column("acknowledged_at_ms", schema.BigInt()).NotNull(),
			schema.Column("version", schema.BigInt()).NotNull(),
		).PrimaryKey("acknowledgement_id").Unique("tenant_id", "alert_fingerprint", "alert_starts_at"),
		schema.NewTable(repository.renderer, noteTable).IfNotExists().Columns(
			schema.Column("note_id", schema.TextKey(191)).NotNull(),
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("alert_fingerprint", schema.TextKey(64)).NotNull(),
			schema.Column("alert_starts_at", schema.TextKey(40)).NotNull(),
			schema.Column("body", schema.Text()).NotNull(),
			schema.Column("created_by", schema.TextKey(191)).NotNull(),
			schema.Column("created_at_ms", schema.BigInt()).NotNull(),
		).PrimaryKey("note_id"),
		schema.NewTable(repository.renderer, maintenanceTable).IfNotExists().Columns(
			schema.Column("window_id", schema.TextKey(191)).NotNull(),
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("owner", schema.TextKey(191)).NotNull(),
			schema.Column("service_name", schema.TextKey(191)).NotNull(),
			schema.Column("alert_name", schema.TextKey(191)).NotNull(),
			schema.Column("reason", schema.Text()).NotNull(),
			schema.Column("starts_at_ms", schema.BigInt()).NotNull(),
			schema.Column("ends_at_ms", schema.BigInt()).NotNull(),
			schema.Column("created_by", schema.TextKey(191)).NotNull(),
			schema.Column("created_at_ms", schema.BigInt()).NotNull(),
			schema.Column("cancelled_at_ms", schema.BigInt()),
			schema.Column("status", schema.TextKey(32)).NotNull(),
			schema.Column("version", schema.BigInt()).NotNull(),
			schema.Column("alertmanager_id", schema.TextKey(191)).NotNull(),
		).PrimaryKey("window_id"),
		schema.NewTable(repository.renderer, receiptTable).IfNotExists().Columns(
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("operation", schema.TextKey(63)).NotNull(),
			schema.Column("key_digest", schema.TextKey(64)).NotNull(),
			schema.Column("user_id", schema.TextKey(191)).NotNull(),
			schema.Column("authorization_revision", schema.TextKey(191)).NotNull(),
			schema.Column("request_digest", schema.TextKey(64)).NotNull(),
			schema.Column("resource_id", schema.TextKey(191)).NotNull(),
			schema.Column("created_at_ms", schema.BigInt()).NotNull(),
		).PrimaryKey("tenant_id", "operation", "key_digest"),
		schema.NewTable(repository.renderer, rateLimitTable).IfNotExists().Columns(
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("user_id", schema.TextKey(191)).NotNull(),
			schema.Column("endpoint_policy", schema.TextKey(191)).NotNull(),
			schema.Column("window_started_at_ms", schema.BigInt()).NotNull(),
			schema.Column("request_count", schema.BigInt()).NotNull(),
		).PrimaryKey("tenant_id", "user_id", "endpoint_policy"),
		schema.NewTable(repository.renderer, securityEventTable).IfNotExists().Columns(
			schema.Column("event_id", schema.TextKey(191)).NotNull(),
			schema.Column("tenant_id", schema.TextKey(191)).NotNull(),
			schema.Column("user_id", schema.TextKey(191)).NotNull(),
			schema.Column("authorization_revision", schema.TextKey(191)).NotNull(),
			schema.Column("endpoint_policy", schema.TextKey(191)).NotNull(),
			schema.Column("method", schema.TextKey(16)).NotNull(),
			schema.Column("reason", schema.TextKey(63)).NotNull(),
			schema.Column("origin_digest", schema.TextKey(64)).NotNull(),
			schema.Column("occurred_at_ms", schema.BigInt()).NotNull(),
		).PrimaryKey("event_id"),
		schema.NewIndex(repository.renderer, "idx_monitoring_notes_occurrence", noteTable).
			IfNotExists().Columns("tenant_id", "alert_fingerprint", "alert_starts_at", "created_at_ms"),
	}
	for _, builder := range statements {
		statement, arguments, err := builder.Build()
		if err != nil {
			return err
		}
		if _, err = repository.database.ExecContext(ctx, statement, arguments...); err != nil {
			return errors.New("prepare operator state schema")
		}
	}
	return nil
}

func (repository *Repository) AllowManagementRequest(ctx context.Context, input domain.ManagementRateLimitRequest) (domain.ManagementRateLimitDecision, error) {
	if repository == nil || ctx == nil || input.Validate() != nil {
		return domain.ManagementRateLimitDecision{}, domain.ErrInvalid
	}
	for attempt := 0; attempt < rateLimitAttempts; attempt++ {
		decision, err := repository.allowManagementRequestOnce(ctx, input)
		if err == nil {
			return decision, nil
		}
		kind := repository.profile.ClassifyError(err)
		if ctx.Err() != nil || kind != ormdriver.ErrorSerialization && kind != ormdriver.ErrorDeadlock {
			return domain.ManagementRateLimitDecision{}, err
		}
	}
	return domain.ManagementRateLimitDecision{}, errors.New("management rate limit contention exceeded")
}

func (repository *Repository) allowManagementRequestOnce(ctx context.Context, input domain.ManagementRateLimitRequest) (domain.ManagementRateLimitDecision, error) {
	transaction, err := repository.profile.BeginWrite(ctx, repository.database)
	if err != nil {
		return domain.ManagementRateLimitDecision{}, fmt.Errorf("begin management rate limit: %w", err)
	}
	defer transaction.Rollback(ctx)
	statement, arguments, err := query.NewInsertBuilder(repository.renderer, rateLimitTable).
		Columns("tenant_id", "user_id", "endpoint_policy", "window_started_at_ms", "request_count").
		Values(input.TenantID, input.UserID, input.EndpointPolicy, input.Now.UTC().UnixMilli(), int64(0)).
		OnConflictDoNothing("tenant_id", "user_id", "endpoint_policy").Build()
	if err != nil {
		return domain.ManagementRateLimitDecision{}, errors.New("build management rate limit bucket")
	}
	if _, err = transaction.ExecContext(ctx, statement, arguments...); err != nil {
		return domain.ManagementRateLimitDecision{}, fmt.Errorf("initialize management rate limit bucket: %w", err)
	}
	selectBuilder := query.NewSelectBuilder(repository.renderer, rateLimitTable).
		Columns("window_started_at_ms", "request_count").
		Where(query.And(query.Equal("tenant_id", input.TenantID), query.Equal("user_id", input.UserID), query.Equal("endpoint_policy", input.EndpointPolicy)))
	selectBuilder, err = repository.profile.ApplyClaimLock(selectBuilder, false)
	if err != nil {
		return domain.ManagementRateLimitDecision{}, errors.New("build management rate limit lock")
	}
	statement, arguments, err = selectBuilder.Build()
	if err != nil {
		return domain.ManagementRateLimitDecision{}, errors.New("build management rate limit lookup")
	}
	var startedAtMS, requestCount int64
	err = transaction.QueryRowContext(ctx, statement, arguments...).Scan(&startedAtMS, &requestCount)
	if err != nil {
		return domain.ManagementRateLimitDecision{}, fmt.Errorf("read management rate limit: %w", err)
	}
	if requestCount < 0 {
		return domain.ManagementRateLimitDecision{}, errors.New("invalid management rate limit count")
	}
	windowStartedAt := time.UnixMilli(startedAtMS).UTC()
	if !input.Now.Before(windowStartedAt.Add(input.Window)) {
		startedAtMS, requestCount = input.Now.UTC().UnixMilli(), 0
	}
	if uint64(requestCount) >= input.Maximum {
		retryAfter := windowStartedAt.Add(input.Window).Sub(input.Now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		if err = transaction.Commit(ctx); err != nil {
			return domain.ManagementRateLimitDecision{}, fmt.Errorf("commit management rate limit: %w", err)
		}
		return domain.ManagementRateLimitDecision{Allowed: false, RetryAfter: retryAfter}, nil
	}
	statement, arguments, err = query.NewUpdateBuilder(repository.renderer, rateLimitTable).
		Set("window_started_at_ms", startedAtMS).Set("request_count", requestCount+1).
		Where(query.And(query.Equal("tenant_id", input.TenantID), query.Equal("user_id", input.UserID), query.Equal("endpoint_policy", input.EndpointPolicy))).Build()
	if err != nil {
		return domain.ManagementRateLimitDecision{}, errors.New("build management rate limit update")
	}
	result, err := transaction.ExecContext(ctx, statement, arguments...)
	if err != nil {
		return domain.ManagementRateLimitDecision{}, fmt.Errorf("update management rate limit: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return domain.ManagementRateLimitDecision{}, errors.New("management rate limit state changed")
	}
	if err = transaction.Commit(ctx); err != nil {
		return domain.ManagementRateLimitDecision{}, fmt.Errorf("commit management rate limit: %w", err)
	}
	return domain.ManagementRateLimitDecision{Allowed: true}, nil
}

func (repository *Repository) RecordManagementSecurityEvent(ctx context.Context, value domain.ManagementSecurityEvent) error {
	if repository == nil || ctx == nil || value.Validate() != nil {
		return domain.ErrInvalid
	}
	_, err := repository.insertManagementSecurityEvent(ctx, repository.database, value)
	return err
}

func (repository *Repository) insertManagementSecurityEvent(ctx context.Context, executor statementExecutor, value domain.ManagementSecurityEvent) (bool, error) {
	statement, arguments, err := query.NewInsertBuilder(repository.renderer, securityEventTable).
		Columns("event_id", "tenant_id", "user_id", "authorization_revision", "endpoint_policy", "method", "reason", "origin_digest", "occurred_at_ms").
		Values(value.EventID, value.TenantID, value.UserID, value.AuthorizationRevision, value.EndpointPolicy, value.Method.String(), value.Reason, value.OriginDigest, value.OccurredAt.UTC().UnixMilli()).
		OnConflictDoNothing("event_id").Build()
	if err != nil {
		return false, errors.New("build management security event")
	}
	result, err := executor.ExecContext(ctx, statement, arguments...)
	if err != nil {
		return false, errors.New("record management security event")
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, errors.New("read management security event result")
	}
	return changed == 1, nil
}

func (repository *Repository) PutAcknowledgement(ctx context.Context, value domain.Acknowledgement, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.Acknowledgement, bool, error) {
	principal := domain.Principal{TenantID: value.TenantID, UserID: value.AcknowledgedBy, AuthorizationRevision: successAudit.AuthorizationRevision}
	if value.Validate() != nil || !successAudit.MatchesMutation(principal, domain.ManagementPolicyAlertAcknowledge, domain.ManagementAuditAlertAcknowledgeSucceeded) {
		return domain.Acknowledgement{}, false, domain.ErrInvalid
	}
	fingerprint := digestJSON(struct {
		AlertFingerprint string `json:"alert_fingerprint"`
		AlertStartsAt    string `json:"alert_starts_at"`
		Reason           string `json:"reason"`
	}{value.AlertFingerprint, value.AlertStartsAt.UTC().Format(time.RFC3339Nano), value.Reason})
	transaction, replayed, resourceID, err := repository.claim(ctx, principal, "acknowledge", idempotencyKey, fingerprint, value.AcknowledgementID, value.AcknowledgedAt)
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	if replayed {
		defer transaction.Rollback(ctx)
		stored, loadErr := repository.loadAcknowledgement(ctx, transaction, value.TenantID, resourceID)
		if loadErr != nil {
			return domain.Acknowledgement{}, false, loadErr
		}
		if commitErr := transaction.Commit(ctx); commitErr != nil {
			return domain.Acknowledgement{}, false, commitErr
		}
		return stored, true, nil
	}
	defer transaction.Rollback(ctx)
	statement, arguments, err := query.NewInsertBuilder(repository.renderer, acknowledgementTable).
		Columns("acknowledgement_id", "tenant_id", "alert_fingerprint", "alert_starts_at", "reason", "acknowledged_by", "acknowledged_at_ms", "version").
		Values(value.AcknowledgementID, value.TenantID, value.AlertFingerprint, value.AlertStartsAt.UTC().Format(time.RFC3339Nano), value.Reason, value.AcknowledgedBy, value.AcknowledgedAt.UnixMilli(), int64(value.Version)).Build()
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	if _, err = transaction.ExecContext(ctx, statement, arguments...); err != nil {
		if repository.profile.ClassifyError(err) == ormdriver.ErrorConstraintViolation {
			return domain.Acknowledgement{}, false, domain.ErrConflict
		}
		return domain.Acknowledgement{}, false, err
	}
	if inserted, auditErr := repository.insertManagementSecurityEvent(ctx, transaction, successAudit); auditErr != nil || !inserted {
		return domain.Acknowledgement{}, false, errors.New("record acknowledgement audit")
	}
	if err = transaction.Commit(ctx); err != nil {
		return domain.Acknowledgement{}, false, err
	}
	return value, false, nil
}

func (repository *Repository) ReplayAcknowledgement(ctx context.Context, principal domain.Principal, rawKey, alertFingerprint string, alertStartsAt time.Time, reason string) (domain.Acknowledgement, bool, error) {
	if repository == nil || ctx == nil || principal.Validate() != nil || rawKey == "" || len(rawKey) > 256 || alertStartsAt.IsZero() {
		return domain.Acknowledgement{}, false, domain.ErrInvalid
	}
	requestDigest := digestJSON(struct {
		AlertFingerprint string `json:"alert_fingerprint"`
		AlertStartsAt    string `json:"alert_starts_at"`
		Reason           string `json:"reason"`
	}{alertFingerprint, alertStartsAt.UTC().Format(time.RFC3339Nano), reason})
	keyDigest := digestBytes([]byte("praxis-monitoring-idempotency-v1\n" + principal.TenantID + "\nacknowledge\n" + rawKey))
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, receiptTable).
		Columns("user_id", "authorization_revision", "request_digest", "resource_id").
		Where(query.And(query.Equal("tenant_id", principal.TenantID), query.Equal("operation", "acknowledge"), query.Equal("key_digest", keyDigest))).Build()
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	var storedUserID, storedAuthorizationRevision, storedDigest, resourceID string
	if err = repository.database.QueryRowContext(ctx, statement, arguments...).Scan(&storedUserID, &storedAuthorizationRevision, &storedDigest, &resourceID); errors.Is(err, sql.ErrNoRows) {
		return domain.Acknowledgement{}, false, nil
	}
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	if subtle.ConstantTimeCompare([]byte(storedUserID), []byte(principal.UserID)) != 1 ||
		subtle.ConstantTimeCompare([]byte(storedAuthorizationRevision), []byte(principal.AuthorizationRevision)) != 1 ||
		subtle.ConstantTimeCompare([]byte(storedDigest), []byte(requestDigest)) != 1 {
		return domain.Acknowledgement{}, false, domain.ErrConflict
	}
	value, err := repository.loadAcknowledgement(ctx, repository.database, principal.TenantID, resourceID)
	if err != nil {
		return domain.Acknowledgement{}, false, err
	}
	return value, true, nil
}

func (repository *Repository) AppendNote(ctx context.Context, value domain.OperatorNote, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.OperatorNote, bool, error) {
	principal := domain.Principal{TenantID: value.TenantID, UserID: value.CreatedBy, AuthorizationRevision: successAudit.AuthorizationRevision}
	if value.Validate() != nil || !successAudit.MatchesMutation(principal, domain.ManagementPolicyIncidentNote, domain.ManagementAuditIncidentNoteSucceeded) {
		return domain.OperatorNote{}, false, domain.ErrInvalid
	}
	fingerprint := digestJSON(struct {
		AlertFingerprint string `json:"alert_fingerprint"`
		AlertStartsAt    string `json:"alert_starts_at"`
		Body             string `json:"body"`
	}{value.AlertFingerprint, value.AlertStartsAt.UTC().Format(time.RFC3339Nano), value.Body})
	transaction, replayed, resourceID, err := repository.claim(ctx, principal, "append_note", idempotencyKey, fingerprint, value.NoteID, value.CreatedAt)
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	defer transaction.Rollback(ctx)
	if replayed {
		stored, loadErr := repository.loadNote(ctx, transaction, value.TenantID, resourceID)
		if loadErr != nil {
			return domain.OperatorNote{}, false, loadErr
		}
		if commitErr := transaction.Commit(ctx); commitErr != nil {
			return domain.OperatorNote{}, false, commitErr
		}
		return stored, true, nil
	}
	statement, arguments, err := query.NewInsertBuilder(repository.renderer, noteTable).
		Columns("note_id", "tenant_id", "alert_fingerprint", "alert_starts_at", "body", "created_by", "created_at_ms").
		Values(value.NoteID, value.TenantID, value.AlertFingerprint, value.AlertStartsAt.UTC().Format(time.RFC3339Nano), value.Body, value.CreatedBy, value.CreatedAt.UnixMilli()).Build()
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	if _, err = transaction.ExecContext(ctx, statement, arguments...); err != nil {
		return domain.OperatorNote{}, false, err
	}
	if inserted, auditErr := repository.insertManagementSecurityEvent(ctx, transaction, successAudit); auditErr != nil || !inserted {
		return domain.OperatorNote{}, false, errors.New("record operator note audit")
	}
	if err = transaction.Commit(ctx); err != nil {
		return domain.OperatorNote{}, false, err
	}
	return value, false, nil
}

func (repository *Repository) ReplayNote(ctx context.Context, principal domain.Principal, rawKey, alertFingerprint string, alertStartsAt time.Time, body string) (domain.OperatorNote, bool, error) {
	if repository == nil || ctx == nil || principal.Validate() != nil || rawKey == "" || len(rawKey) > 256 || alertStartsAt.IsZero() {
		return domain.OperatorNote{}, false, domain.ErrInvalid
	}
	requestDigest := digestJSON(struct {
		AlertFingerprint string `json:"alert_fingerprint"`
		AlertStartsAt    string `json:"alert_starts_at"`
		Body             string `json:"body"`
	}{alertFingerprint, alertStartsAt.UTC().Format(time.RFC3339Nano), body})
	keyDigest := digestBytes([]byte("praxis-monitoring-idempotency-v1\n" + principal.TenantID + "\nappend_note\n" + rawKey))
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, receiptTable).
		Columns("user_id", "authorization_revision", "request_digest", "resource_id").
		Where(query.And(query.Equal("tenant_id", principal.TenantID), query.Equal("operation", "append_note"), query.Equal("key_digest", keyDigest))).Build()
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	var storedUserID, storedAuthorizationRevision, storedDigest, resourceID string
	if err = repository.database.QueryRowContext(ctx, statement, arguments...).Scan(&storedUserID, &storedAuthorizationRevision, &storedDigest, &resourceID); errors.Is(err, sql.ErrNoRows) {
		return domain.OperatorNote{}, false, nil
	}
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	if subtle.ConstantTimeCompare([]byte(storedUserID), []byte(principal.UserID)) != 1 ||
		subtle.ConstantTimeCompare([]byte(storedAuthorizationRevision), []byte(principal.AuthorizationRevision)) != 1 ||
		subtle.ConstantTimeCompare([]byte(storedDigest), []byte(requestDigest)) != 1 {
		return domain.OperatorNote{}, false, domain.ErrConflict
	}
	value, err := repository.loadNote(ctx, repository.database, principal.TenantID, resourceID)
	if err != nil {
		return domain.OperatorNote{}, false, err
	}
	return value, true, nil
}

func (repository *Repository) ReadIncidentTimeline(ctx context.Context, tenantID, alertFingerprint string, alertStartsAt time.Time) (domain.IncidentTimeline, error) {
	if repository == nil || ctx == nil || tenantID == "" || alertFingerprint == "" || alertStartsAt.IsZero() {
		return domain.IncidentTimeline{}, domain.ErrInvalid
	}
	canonicalStartsAt := alertStartsAt.UTC().Format(time.RFC3339Nano)
	acknowledgementStatement, acknowledgementArguments, err := query.NewSelectBuilder(repository.renderer, acknowledgementTable).
		Columns("acknowledgement_id", "tenant_id", "alert_fingerprint", "alert_starts_at", "reason", "acknowledged_by", "acknowledged_at_ms", "version").
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("alert_fingerprint", alertFingerprint), query.Equal("alert_starts_at", canonicalStartsAt))).Build()
	if err != nil {
		return domain.IncidentTimeline{}, err
	}
	result := domain.IncidentTimeline{Notes: []domain.OperatorNote{}}
	acknowledgement, err := scanAcknowledgement(repository.database.QueryRowContext(ctx, acknowledgementStatement, acknowledgementArguments...))
	if err == nil {
		result.Acknowledgement = &acknowledgement
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.IncidentTimeline{}, err
	}
	noteStatement, noteArguments, err := query.NewSelectBuilder(repository.renderer, noteTable).
		Columns("note_id", "tenant_id", "alert_fingerprint", "alert_starts_at", "body", "created_by", "created_at_ms").
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("alert_fingerprint", alertFingerprint), query.Equal("alert_starts_at", canonicalStartsAt))).
		OrderBy(query.Descending("created_at_ms")).Limit(100).Build()
	if err != nil {
		return domain.IncidentTimeline{}, err
	}
	rows, err := repository.database.QueryContext(ctx, noteStatement, noteArguments...)
	if err != nil {
		return domain.IncidentTimeline{}, err
	}
	defer rows.Close()
	for rows.Next() {
		note, scanErr := scanNote(rows)
		if scanErr != nil {
			return domain.IncidentTimeline{}, scanErr
		}
		result.Notes = append(result.Notes, note)
	}
	if err = rows.Err(); err != nil {
		return domain.IncidentTimeline{}, err
	}
	if result.Validate(tenantID, alertFingerprint, alertStartsAt) != nil {
		return domain.IncidentTimeline{}, errors.New("stored incident timeline is invalid")
	}
	return result, nil
}

func (repository *Repository) PutMaintenanceWindow(ctx context.Context, value domain.MaintenanceWindow, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error) {
	principal := domain.Principal{TenantID: value.TenantID, UserID: value.CreatedBy, AuthorizationRevision: successAudit.AuthorizationRevision}
	if value.Validate() != nil || !successAudit.MatchesMutation(principal, domain.ManagementPolicyMaintenanceCreate, domain.ManagementAuditMaintenanceCreateSucceeded) {
		return domain.MaintenanceWindow{}, false, domain.ErrInvalid
	}
	fingerprint := digestJSON(struct {
		Owner       string `json:"owner"`
		ServiceName string `json:"service_name"`
		AlertName   string `json:"alert_name"`
		Reason      string `json:"reason"`
		StartsAtMS  int64  `json:"starts_at_ms"`
		EndsAtMS    int64  `json:"ends_at_ms"`
	}{value.Owner, value.ServiceName, value.AlertName, value.Reason, value.StartsAt.UnixMilli(), value.EndsAt.UnixMilli()})
	transaction, replayed, resourceID, err := repository.claim(ctx, principal, "create_maintenance", idempotencyKey, fingerprint, value.WindowID, value.CreatedAt)
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	defer transaction.Rollback(ctx)
	if replayed {
		stored, loadErr := repository.loadMaintenance(ctx, transaction, value.TenantID, resourceID)
		if loadErr != nil {
			return domain.MaintenanceWindow{}, false, loadErr
		}
		if commitErr := transaction.Commit(ctx); commitErr != nil {
			return domain.MaintenanceWindow{}, false, commitErr
		}
		return stored, true, nil
	}
	statement, arguments, err := query.NewInsertBuilder(repository.renderer, maintenanceTable).
		Columns("window_id", "tenant_id", "owner", "service_name", "alert_name", "reason", "starts_at_ms", "ends_at_ms", "created_by", "created_at_ms", "cancelled_at_ms", "status", "version", "alertmanager_id").
		Values(value.WindowID, value.TenantID, value.Owner, value.ServiceName, value.AlertName, value.Reason, value.StartsAt.UnixMilli(), value.EndsAt.UnixMilli(), value.CreatedBy, value.CreatedAt.UnixMilli(), nil, string(value.Status), int64(value.Version), value.AlertmanagerID).Build()
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	if _, err = transaction.ExecContext(ctx, statement, arguments...); err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	statement, arguments, err = query.NewInsertBuilder(repository.renderer, silenceSyncTable).
		Columns("tenant_id", "window_id", "desired_state", "delivery_state", "delivery_attempt", "available_at_ms", "lease_owner", "lease_until_ms", "last_error_code", "external_id", "created_at_ms", "updated_at_ms").
		Values(value.TenantID, value.WindowID, string(domain.SilenceDesiredActive), silenceStatePending, int64(0), value.CreatedAt.UnixMilli(), "", int64(0), "", "", value.CreatedAt.UnixMilli(), value.CreatedAt.UnixMilli()).Build()
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	if _, err = transaction.ExecContext(ctx, statement, arguments...); err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	if inserted, auditErr := repository.insertManagementSecurityEvent(ctx, transaction, successAudit); auditErr != nil || !inserted {
		return domain.MaintenanceWindow{}, false, errors.New("record maintenance creation audit")
	}
	if err = transaction.Commit(ctx); err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	return value, false, nil
}

func (repository *Repository) CancelMaintenanceWindow(ctx context.Context, principal domain.Principal, windowID string, expectedVersion uint64, idempotencyKey string, now time.Time, successAudit domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error) {
	if !successAudit.MatchesMutation(principal, domain.ManagementPolicyMaintenanceCancel, domain.ManagementAuditMaintenanceCancelSucceeded) {
		return domain.MaintenanceWindow{}, false, domain.ErrInvalid
	}
	fingerprint := digestJSON(struct {
		WindowID        string `json:"window_id"`
		ExpectedVersion uint64 `json:"expected_version"`
	}{windowID, expectedVersion})
	transaction, replayed, resourceID, err := repository.claim(ctx, principal, "cancel_maintenance", idempotencyKey, fingerprint, windowID, now)
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	defer transaction.Rollback(ctx)
	stored, err := repository.loadMaintenance(ctx, transaction, principal.TenantID, resourceID)
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	if replayed {
		if stored.Status != domain.MaintenanceCancelled || stored.Version != expectedVersion+1 {
			return domain.MaintenanceWindow{}, false, domain.ErrConflict
		}
		if err = transaction.Commit(ctx); err != nil {
			return domain.MaintenanceWindow{}, false, err
		}
		return stored, true, nil
	}
	cancelled, err := stored.Cancel(now, expectedVersion)
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	statement, arguments, err := query.NewUpdateBuilder(repository.renderer, maintenanceTable).
		Set("status", string(cancelled.Status)).Set("cancelled_at_ms", cancelled.CancelledAt.UnixMilli()).Set("version", int64(cancelled.Version)).
		Where(query.And(query.Equal("tenant_id", principal.TenantID), query.Equal("window_id", windowID), query.Equal("version", int64(expectedVersion)))).Build()
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	result, err := transaction.ExecContext(ctx, statement, arguments...)
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return domain.MaintenanceWindow{}, false, domain.ErrConflict
	}
	syncState, err := repository.setSilenceDesiredCancelled(ctx, transaction, principal.TenantID, windowID, now)
	if err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	cancelled.SilenceState = syncState
	if inserted, auditErr := repository.insertManagementSecurityEvent(ctx, transaction, successAudit); auditErr != nil || !inserted {
		return domain.MaintenanceWindow{}, false, errors.New("record maintenance cancellation audit")
	}
	if err = transaction.Commit(ctx); err != nil {
		return domain.MaintenanceWindow{}, false, err
	}
	return cancelled, false, nil
}

func (repository *Repository) ListMaintenanceWindows(ctx context.Context, tenantID string, now time.Time) ([]domain.MaintenanceWindow, error) {
	items, _, err := repository.ListMaintenanceWindowsPage(ctx, tenantID, now, 1, 500)
	return items, err
}

func (repository *Repository) ListMaintenanceWindowsPage(ctx context.Context, tenantID string, now time.Time, page, pageSize int) ([]domain.MaintenanceWindow, int64, error) {
	if page < 1 || pageSize < 1 || pageSize > 500 {
		return nil, 0, domain.ErrInvalid
	}
	countStatement, countArguments, err := query.NewSelectBuilder(repository.renderer, maintenanceTable).
		Projections(query.Project(query.CountAll())).
		Where(query.Equal("tenant_id", tenantID)).Build()
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err = repository.database.QueryRowContext(ctx, countStatement, countArguments...).Scan(&total); err != nil {
		return nil, 0, err
	}
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, maintenanceTable).
		Columns("window_id", "tenant_id", "owner", "service_name", "alert_name", "reason", "starts_at_ms", "ends_at_ms", "created_by", "created_at_ms", "cancelled_at_ms", "status", "version", "alertmanager_id").
		Where(query.Equal("tenant_id", tenantID)).OrderBy(query.Descending("starts_at_ms")).Limit(pageSize).Offset((page - 1) * pageSize).Build()
	if err != nil {
		return nil, 0, err
	}
	rows, err := repository.database.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	values := make([]domain.MaintenanceWindow, 0)
	for rows.Next() {
		value, scanErr := scanMaintenance(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		if value.Status == domain.MaintenanceScheduled && !now.Before(value.StartsAt) {
			value.Status = domain.MaintenanceActive
		}
		if value.Status != domain.MaintenanceCancelled && !now.Before(value.EndsAt) {
			value.Status = domain.MaintenanceEnded
		}
		values = append(values, value)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if err = repository.attachSilenceSync(ctx, values, tenantID); err != nil {
		return nil, 0, err
	}
	return values, total, nil
}

func (repository *Repository) claim(ctx context.Context, principal domain.Principal, operation, rawKey, requestDigest, resourceID string, now time.Time) (ormdriver.Transaction, bool, string, error) {
	if repository == nil || ctx == nil || principal.Validate() != nil || operation == "" || rawKey == "" || len(rawKey) > 256 || len(requestDigest) != 64 || resourceID == "" {
		return nil, false, "", domain.ErrInvalid
	}
	keyDigest := digestBytes([]byte("praxis-monitoring-idempotency-v1\n" + principal.TenantID + "\n" + operation + "\n" + rawKey))
	transaction, err := repository.profile.BeginWrite(ctx, repository.database)
	if err != nil {
		return nil, false, "", err
	}
	statement, arguments, err := query.NewInsertBuilder(repository.renderer, receiptTable).
		Columns("tenant_id", "operation", "key_digest", "user_id", "authorization_revision", "request_digest", "resource_id", "created_at_ms").
		Values(principal.TenantID, operation, keyDigest, principal.UserID, principal.AuthorizationRevision, requestDigest, resourceID, now.UTC().UnixMilli()).
		OnConflictDoNothing("tenant_id", "operation", "key_digest").Build()
	if err != nil {
		_ = transaction.Rollback(ctx)
		return nil, false, "", err
	}
	result, err := transaction.ExecContext(ctx, statement, arguments...)
	if err != nil {
		_ = transaction.Rollback(ctx)
		return nil, false, "", err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		_ = transaction.Rollback(ctx)
		return nil, false, "", err
	}
	if changed == 1 {
		return transaction, false, resourceID, nil
	}
	statement, arguments, err = query.NewSelectBuilder(repository.renderer, receiptTable).
		Columns("user_id", "authorization_revision", "request_digest", "resource_id").
		Where(query.And(query.Equal("tenant_id", principal.TenantID), query.Equal("operation", operation), query.Equal("key_digest", keyDigest))).Build()
	if err != nil {
		_ = transaction.Rollback(ctx)
		return nil, false, "", err
	}
	var storedUserID, storedAuthorizationRevision, storedDigest, storedResourceID string
	if err = transaction.QueryRowContext(ctx, statement, arguments...).Scan(&storedUserID, &storedAuthorizationRevision, &storedDigest, &storedResourceID); err != nil {
		_ = transaction.Rollback(ctx)
		return nil, false, "", err
	}
	if subtle.ConstantTimeCompare([]byte(storedUserID), []byte(principal.UserID)) != 1 ||
		subtle.ConstantTimeCompare([]byte(storedAuthorizationRevision), []byte(principal.AuthorizationRevision)) != 1 ||
		subtle.ConstantTimeCompare([]byte(storedDigest), []byte(requestDigest)) != 1 {
		_ = transaction.Rollback(ctx)
		return nil, false, "", domain.ErrConflict
	}
	return transaction, true, storedResourceID, nil
}

func (repository *Repository) loadAcknowledgement(ctx context.Context, database sqlhost.DBTX, tenantID, id string) (domain.Acknowledgement, error) {
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, acknowledgementTable).
		Columns("acknowledgement_id", "tenant_id", "alert_fingerprint", "alert_starts_at", "reason", "acknowledged_by", "acknowledged_at_ms", "version").
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("acknowledgement_id", id))).Build()
	if err != nil {
		return domain.Acknowledgement{}, err
	}
	value, err := scanAcknowledgement(database.QueryRowContext(ctx, statement, arguments...))
	return value, mapNotFound(err)
}

func (repository *Repository) loadNote(ctx context.Context, database sqlhost.DBTX, tenantID, id string) (domain.OperatorNote, error) {
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, noteTable).
		Columns("note_id", "tenant_id", "alert_fingerprint", "alert_starts_at", "body", "created_by", "created_at_ms").
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("note_id", id))).Build()
	if err != nil {
		return domain.OperatorNote{}, err
	}
	value, err := scanNote(database.QueryRowContext(ctx, statement, arguments...))
	return value, mapNotFound(err)
}

func scanAcknowledgement(row rowScanner) (domain.Acknowledgement, error) {
	var value domain.Acknowledgement
	var alertStartsAt string
	var acknowledgedAt int64
	if err := row.Scan(&value.AcknowledgementID, &value.TenantID, &value.AlertFingerprint, &alertStartsAt, &value.Reason, &value.AcknowledgedBy, &acknowledgedAt, &value.Version); err != nil {
		return domain.Acknowledgement{}, err
	}
	parsedStartsAt, err := time.Parse(time.RFC3339Nano, alertStartsAt)
	if err != nil || parsedStartsAt.UTC().Format(time.RFC3339Nano) != alertStartsAt {
		return domain.Acknowledgement{}, errors.New("stored acknowledgement is invalid")
	}
	value.AlertStartsAt = parsedStartsAt.UTC()
	value.AcknowledgedAt = time.UnixMilli(acknowledgedAt).UTC()
	if value.Validate() != nil {
		return domain.Acknowledgement{}, errors.New("stored acknowledgement is invalid")
	}
	return value, nil
}

func scanNote(row rowScanner) (domain.OperatorNote, error) {
	var value domain.OperatorNote
	var alertStartsAt string
	var createdAt int64
	if err := row.Scan(&value.NoteID, &value.TenantID, &value.AlertFingerprint, &alertStartsAt, &value.Body, &value.CreatedBy, &createdAt); err != nil {
		return domain.OperatorNote{}, err
	}
	parsedStartsAt, err := time.Parse(time.RFC3339Nano, alertStartsAt)
	if err != nil || parsedStartsAt.UTC().Format(time.RFC3339Nano) != alertStartsAt {
		return domain.OperatorNote{}, errors.New("stored operator note is invalid")
	}
	value.AlertStartsAt = parsedStartsAt.UTC()
	value.CreatedAt = time.UnixMilli(createdAt).UTC()
	if value.Validate() != nil {
		return domain.OperatorNote{}, errors.New("stored operator note is invalid")
	}
	return value, nil
}

func (repository *Repository) loadMaintenance(ctx context.Context, database sqlhost.DBTX, tenantID, id string) (domain.MaintenanceWindow, error) {
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, maintenanceTable).
		Columns("window_id", "tenant_id", "owner", "service_name", "alert_name", "reason", "starts_at_ms", "ends_at_ms", "created_by", "created_at_ms", "cancelled_at_ms", "status", "version", "alertmanager_id").
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("window_id", id))).Build()
	if err != nil {
		return domain.MaintenanceWindow{}, err
	}
	value, err := scanMaintenance(database.QueryRowContext(ctx, statement, arguments...))
	if err != nil {
		return domain.MaintenanceWindow{}, mapNotFound(err)
	}
	if err = repository.loadSilenceSync(ctx, database, &value); err != nil {
		return domain.MaintenanceWindow{}, err
	}
	return value, nil
}

type rowScanner interface{ Scan(...any) error }

func scanMaintenance(row rowScanner) (domain.MaintenanceWindow, error) {
	var value domain.MaintenanceWindow
	var startsAt, endsAt, createdAt int64
	var cancelledAt sql.NullInt64
	var status string
	if err := row.Scan(&value.WindowID, &value.TenantID, &value.Owner, &value.ServiceName, &value.AlertName, &value.Reason, &startsAt, &endsAt, &value.CreatedBy, &createdAt, &cancelledAt, &status, &value.Version, &value.AlertmanagerID); err != nil {
		return domain.MaintenanceWindow{}, err
	}
	value.StartsAt, value.EndsAt, value.CreatedAt = time.UnixMilli(startsAt).UTC(), time.UnixMilli(endsAt).UTC(), time.UnixMilli(createdAt).UTC()
	value.Status = domain.MaintenanceStatus(status)
	value.SilenceState = domain.SilenceSyncPending
	if cancelledAt.Valid {
		cancelled := time.UnixMilli(cancelledAt.Int64).UTC()
		value.CancelledAt = &cancelled
	}
	if value.Validate() != nil {
		return domain.MaintenanceWindow{}, errors.New("stored maintenance window is invalid")
	}
	return value, nil
}

func (repository *Repository) setSilenceDesiredCancelled(ctx context.Context, database ormdriver.Transaction, tenantID, windowID string, now time.Time) (domain.SilenceSyncState, error) {
	selectBuilder := query.NewSelectBuilder(repository.renderer, silenceSyncTable).
		Columns("delivery_state").
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("window_id", windowID)))
	selectBuilder, err := repository.profile.ApplyClaimLock(selectBuilder, false)
	if err != nil {
		return "", err
	}
	statement, arguments, err := selectBuilder.Build()
	if err != nil {
		return "", err
	}
	var current string
	if err = database.QueryRowContext(ctx, statement, arguments...).Scan(&current); err != nil {
		return "", mapNotFound(err)
	}
	update := query.NewUpdateBuilder(repository.renderer, silenceSyncTable).
		Set("desired_state", string(domain.SilenceDesiredCancelled)).
		Set("available_at_ms", now.UTC().UnixMilli()).
		Set("last_error_code", "").
		Set("updated_at_ms", now.UTC().UnixMilli()).
		Where(query.And(query.Equal("tenant_id", tenantID), query.Equal("window_id", windowID)))
	resultState := domain.SilenceSyncDelivering
	if current != silenceStateDelivering {
		update = update.Set("delivery_state", silenceStatePending).Set("lease_owner", "").Set("lease_until_ms", int64(0))
		resultState = domain.SilenceSyncPending
	}
	statement, arguments, err = update.Build()
	if err != nil {
		return "", err
	}
	result, err := database.ExecContext(ctx, statement, arguments...)
	if err != nil {
		return "", err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return "", domain.ErrConflict
	}
	return resultState, nil
}

func (repository *Repository) loadSilenceSync(ctx context.Context, database sqlhost.DBTX, value *domain.MaintenanceWindow) error {
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, silenceSyncTable).
		Columns("delivery_state", "delivery_attempt", "last_error_code", "external_id").
		Where(query.And(query.Equal("tenant_id", value.TenantID), query.Equal("window_id", value.WindowID))).Build()
	if err != nil {
		return err
	}
	var state, errorCode, externalID string
	var attempt int64
	if err = database.QueryRowContext(ctx, statement, arguments...).Scan(&state, &attempt, &errorCode, &externalID); err != nil {
		return mapNotFound(err)
	}
	return applySilenceSync(value, state, attempt, errorCode, externalID)
}

func (repository *Repository) attachSilenceSync(ctx context.Context, values []domain.MaintenanceWindow, tenantID string) error {
	statement, arguments, err := query.NewSelectBuilder(repository.renderer, silenceSyncTable).
		Columns("window_id", "delivery_state", "delivery_attempt", "last_error_code", "external_id").
		Where(query.Equal("tenant_id", tenantID)).Limit(500).Build()
	if err != nil {
		return err
	}
	rows, err := repository.database.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := make(map[string]int, len(values))
	for index := range values {
		byID[values[index].WindowID] = index
	}
	seen := make(map[string]struct{}, len(values))
	for rows.Next() {
		var windowID, state, errorCode, externalID string
		var attempt int64
		if err = rows.Scan(&windowID, &state, &attempt, &errorCode, &externalID); err != nil {
			return err
		}
		index, exists := byID[windowID]
		if !exists {
			continue
		}
		if err = applySilenceSync(&values[index], state, attempt, errorCode, externalID); err != nil {
			return err
		}
		seen[windowID] = struct{}{}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(seen) != len(values) {
		return errors.New("maintenance silence sync state is incomplete")
	}
	return nil
}

func applySilenceSync(value *domain.MaintenanceWindow, state string, attempt int64, errorCode, externalID string) error {
	if value == nil || attempt < 0 {
		return errors.New("stored silence sync state is invalid")
	}
	value.SilenceState = domain.SilenceSyncState(state)
	value.SyncAttempt = uint64(attempt)
	value.SyncErrorCode = errorCode
	value.AlertmanagerID = externalID
	if value.Validate() != nil {
		return errors.New("stored silence sync state is invalid")
	}
	return nil
}

func digestJSON(value any) string {
	payload, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return digestBytes(payload)
}

func digestBytes(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func mapNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}
