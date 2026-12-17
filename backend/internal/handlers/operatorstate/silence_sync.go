package operatorstate

import (
	"context"
	"errors"
	"log/slog"
	"time"

	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
	"github.com/domainry/praxis-monitoring/internal/observability"
)

type DispatchSilenceSyncCapabilities interface {
	ClaimSilenceSync(context.Context, string, time.Time, time.Duration, int) ([]domain.SilenceSyncWork, error)
	MarkSilenceSyncApplied(context.Context, string, string, domain.SilenceDesiredState, string, string, time.Time) error
	MarkSilenceSyncRetry(context.Context, string, string, domain.SilenceDesiredState, string, string, time.Time, time.Time) error
	EnsureSilence(context.Context, string, domain.MaintenanceWindow) (string, error)
	DeleteSilence(context.Context, string, string, string) error
	Now() time.Time
}

type SilenceSyncConfig = domain.SilenceSyncConfig

type SilenceSyncResult struct {
	Claimed int
	Applied int
	Retried int
}

func DispatchSilenceSync(
	ctx context.Context,
	capabilities DispatchSilenceSyncCapabilities,
	config SilenceSyncConfig,
) (SilenceSyncResult, error) {
	if ctx == nil || capabilities == nil || !config.IsValid() {
		return SilenceSyncResult{}, domain.ErrInvalid
	}
	now := capabilities.Now().UTC()
	if now.IsZero() {
		return SilenceSyncResult{}, domain.ErrInvalid
	}
	items, err := capabilities.ClaimSilenceSync(ctx, config.WorkerID, now, config.Lease, config.Limit)
	if err != nil {
		observability.LogBizEvent(ctx, nil, slog.LevelError, "praxis-monitoring", "monitoring.silence_sync.claim_failed", map[string]any{
			"worker_id":  config.WorkerID,
			"stage":      "claim",
			"error_code": err.Error(),
			"retryable":  true,
		})
		return SilenceSyncResult{}, err
	}
	result := SilenceSyncResult{Claimed: len(items)}
	for _, item := range items {
		if item.Validate() != nil {
			return result, domain.ErrInvalid
		}
		externalID := item.Window.AlertmanagerID
		switch item.DesiredState {
		case domain.SilenceDesiredActive:
			if !now.Before(item.Window.EndsAt) {
				externalID, err = "", nil
			} else {
				externalID, err = capabilities.EnsureSilence(ctx, item.Window.TenantID, item.Window)
			}
		case domain.SilenceDesiredCancelled:
			err = capabilities.DeleteSilence(ctx, item.Window.TenantID, item.Window.WindowID, externalID)
		}
		if err == nil {
			if markErr := capabilities.MarkSilenceSyncApplied(ctx, item.Window.TenantID, item.Window.WindowID, item.DesiredState, config.WorkerID, externalID, now); markErr != nil {
				return result, markErr
			}
			observability.LogBizEvent(ctx, nil, slog.LevelInfo, "praxis-monitoring", "monitoring.silence_sync.applied", map[string]any{
				"tenant_id":     item.Window.TenantID,
				"window_id":     item.Window.WindowID,
				"desired_state": string(item.DesiredState),
				"external_id":   externalID,
				"attempt":       item.Attempt,
			})
			result.Applied++
			continue
		}
		errorCode := classifySilenceError(err)
		availableAt := now.Add(silenceRetryDelay(config, item.Attempt))
		observability.LogBizEvent(ctx, nil, slog.LevelWarn, "praxis-monitoring", "monitoring.silence_sync.retry", map[string]any{
			"tenant_id":     item.Window.TenantID,
			"window_id":     item.Window.WindowID,
			"desired_state": string(item.DesiredState),
			"attempt":       item.Attempt,
			"error_code":    errorCode,
			"retryable":     true,
		})
		if markErr := capabilities.MarkSilenceSyncRetry(ctx, item.Window.TenantID, item.Window.WindowID, item.DesiredState, config.WorkerID, errorCode, availableAt, now); markErr != nil {
			return result, markErr
		}
		result.Retried++
	}
	return result, nil
}

func classifySilenceError(err error) string {
	if errors.Is(err, monitoringdomain.ErrAlertSourceNotConfigured) {
		return "alertmanager_not_configured"
	}
	return "alertmanager_unavailable"
}

func silenceRetryDelay(config SilenceSyncConfig, attempt uint64) time.Duration {
	shift := attempt - 1
	if shift > 10 {
		shift = 10
	}
	delay := config.RetryBase * time.Duration(1<<shift)
	if delay > config.MaxRetryDelay {
		return config.MaxRetryDelay
	}
	return delay
}
