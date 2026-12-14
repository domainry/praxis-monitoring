package operatorstate

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/domainry/domainry-orm/query"
	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
)

type SilenceSyncStats struct {
	Depth           int
	Retrying        int
	OldestCreatedAt time.Time
}

func (repository *Repository) SilenceSyncStats(ctx context.Context) (SilenceSyncStats, error) {
	if repository == nil || ctx == nil {
		return SilenceSyncStats{}, domain.ErrInvalid
	}
	pending := query.NewSelectBuilder(repository.renderer, silenceSyncTable).
		Projections(query.Project(query.CountAll()), query.Project(query.Min(query.Column("created_at_ms")))).
		Where(query.In("delivery_state", silenceStatePending, silenceStateRetry, silenceStateDelivering))
	statement, arguments, err := pending.Build()
	if err != nil {
		return SilenceSyncStats{}, err
	}
	var depth int64
	var oldest sql.NullInt64
	if err = repository.database.QueryRowContext(ctx, statement, arguments...).Scan(&depth, &oldest); err != nil || depth < 0 {
		return SilenceSyncStats{}, errors.New("read silence sync stats")
	}
	retries := query.NewSelectBuilder(repository.renderer, silenceSyncTable).
		Projections(query.Project(query.CountAll())).Where(query.Equal("delivery_state", silenceStateRetry))
	statement, arguments, err = retries.Build()
	if err != nil {
		return SilenceSyncStats{}, err
	}
	var retrying int64
	if err = repository.database.QueryRowContext(ctx, statement, arguments...).Scan(&retrying); err != nil || retrying < 0 {
		return SilenceSyncStats{}, errors.New("read silence retry stats")
	}
	value := SilenceSyncStats{Depth: int(depth), Retrying: int(retrying)}
	if oldest.Valid {
		value.OldestCreatedAt = time.UnixMilli(oldest.Int64).UTC()
	}
	return value, nil
}

func (repository *Repository) ClaimSilenceSync(ctx context.Context, worker string, now time.Time, lease time.Duration, limit int) ([]domain.SilenceSyncWork, error) {
	if repository == nil || ctx == nil || !safeSyncKey(worker, 191) || now.IsZero() || lease < 5*time.Second || lease > 5*time.Minute || limit < 1 || limit > 100 {
		return nil, domain.ErrInvalid
	}
	transaction, err := repository.profile.BeginWrite(ctx, repository.database)
	if err != nil {
		return nil, err
	}
	defer transaction.Rollback(ctx)
	nowMS, leaseUntilMS := now.UTC().UnixMilli(), now.Add(lease).UTC().UnixMilli()
	selectCandidates := query.NewSelectBuilder(repository.renderer, silenceSyncTable).
		Columns("tenant_id", "window_id").
		Where(query.And(
			query.In("delivery_state", silenceStatePending, silenceStateRetry, silenceStateDelivering),
			query.LessThanOrEqual("available_at_ms", nowMS),
			query.LessThanOrEqual("lease_until_ms", nowMS),
		)).
		OrderBy(query.Ascending("created_at_ms"), query.Ascending("tenant_id"), query.Ascending("window_id")).
		Limit(limit)
	if repository.profile.Capabilities().SkipLocked {
		selectCandidates, err = repository.profile.ApplyClaimLock(selectCandidates, true)
		if err != nil {
			return nil, err
		}
	}
	statement, arguments, err := selectCandidates.Build()
	if err != nil {
		return nil, err
	}
	rows, err := transaction.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	type candidate struct{ tenantID, windowID string }
	candidates := make([]candidate, 0, limit)
	for rows.Next() {
		var value candidate
		if err = rows.Scan(&value.tenantID, &value.windowID); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, value)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	claimed := make([]domain.SilenceSyncWork, 0, len(candidates))
	for _, candidate := range candidates {
		update := query.NewUpdateBuilder(repository.renderer, silenceSyncTable).
			Set("delivery_state", silenceStateDelivering).
			Set("lease_owner", worker).
			Set("lease_until_ms", leaseUntilMS).
			Set("updated_at_ms", nowMS).
			SetExpression("delivery_attempt", query.Add(query.Column("delivery_attempt"), query.Value(1))).
			Where(query.And(
				query.Equal("tenant_id", candidate.tenantID), query.Equal("window_id", candidate.windowID),
				query.In("delivery_state", silenceStatePending, silenceStateRetry, silenceStateDelivering),
				query.LessThanOrEqual("available_at_ms", nowMS), query.LessThanOrEqual("lease_until_ms", nowMS),
			))
		statement, arguments, err = update.Build()
		if err != nil {
			return nil, err
		}
		result, updateErr := transaction.ExecContext(ctx, statement, arguments...)
		if updateErr != nil {
			return nil, updateErr
		}
		changed, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return nil, rowsErr
		}
		if changed != 1 {
			continue
		}
		window, loadErr := repository.loadMaintenance(ctx, transaction, candidate.tenantID, candidate.windowID)
		if loadErr != nil {
			return nil, loadErr
		}
		statement, arguments, err = query.NewSelectBuilder(repository.renderer, silenceSyncTable).
			Columns("desired_state", "delivery_attempt").
			Where(query.And(query.Equal("tenant_id", candidate.tenantID), query.Equal("window_id", candidate.windowID))).Build()
		if err != nil {
			return nil, err
		}
		var desired string
		var attempt int64
		if err = transaction.QueryRowContext(ctx, statement, arguments...).Scan(&desired, &attempt); err != nil || attempt <= 0 {
			return nil, errors.New("read claimed silence sync")
		}
		work := domain.SilenceSyncWork{Window: window, DesiredState: domain.SilenceDesiredState(desired), Attempt: uint64(attempt)}
		if work.Validate() != nil {
			return nil, errors.New("claimed silence sync is invalid")
		}
		claimed = append(claimed, work)
	}
	if err = transaction.Commit(ctx); err != nil {
		return nil, err
	}
	return claimed, nil
}

func (repository *Repository) MarkSilenceSyncApplied(ctx context.Context, tenantID, windowID string, desired domain.SilenceDesiredState, worker, externalID string, now time.Time) error {
	if !safeSyncKey(externalID, 191) && externalID != "" {
		return domain.ErrInvalid
	}
	return repository.finishSilenceSync(ctx, tenantID, windowID, desired, worker, silenceStateApplied, "", externalID, now, now)
}

func (repository *Repository) MarkSilenceSyncRetry(ctx context.Context, tenantID, windowID string, desired domain.SilenceDesiredState, worker, errorCode string, availableAt, now time.Time) error {
	if !safeSyncKey(errorCode, 191) || availableAt.Before(now) {
		return domain.ErrInvalid
	}
	return repository.finishSilenceSync(ctx, tenantID, windowID, desired, worker, silenceStateRetry, errorCode, "", availableAt, now)
}

func (repository *Repository) finishSilenceSync(
	ctx context.Context,
	tenantID, windowID string,
	desired domain.SilenceDesiredState,
	worker, state, errorCode, externalID string,
	availableAt, now time.Time,
) error {
	if repository == nil || ctx == nil || !safeSyncKey(tenantID, 191) || !safeSyncKey(windowID, 191) || !safeSyncKey(worker, 191) ||
		now.IsZero() || availableAt.IsZero() || desired != domain.SilenceDesiredActive && desired != domain.SilenceDesiredCancelled {
		return domain.ErrInvalid
	}
	update := query.NewUpdateBuilder(repository.renderer, silenceSyncTable).
		Set("delivery_state", state).
		Set("available_at_ms", availableAt.UTC().UnixMilli()).
		Set("lease_owner", "").
		Set("lease_until_ms", int64(0)).
		Set("last_error_code", errorCode).
		Set("updated_at_ms", now.UTC().UnixMilli())
	if state == silenceStateApplied {
		update = update.Set("external_id", externalID)
	}
	statement, arguments, err := update.Where(query.And(
		query.Equal("tenant_id", tenantID), query.Equal("window_id", windowID),
		query.Equal("desired_state", string(desired)), query.Equal("delivery_state", silenceStateDelivering), query.Equal("lease_owner", worker),
	)).Build()
	if err != nil {
		return err
	}
	result, err := repository.database.ExecContext(ctx, statement, arguments...)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return domain.ErrConflict
	}
	return nil
}

func safeSyncKey(value string, maximum int) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maximum {
		return false
	}
	for _, current := range value {
		if current >= 'a' && current <= 'z' || current >= 'A' && current <= 'Z' || current >= '0' && current <= '9' || current == '_' || current == '-' || current == '.' || current == ':' {
			continue
		}
		return false
	}
	return true
}
