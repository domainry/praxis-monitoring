package operatorstate

import "context"

const (
	operatorStateMigrationChecksum = "7b6fdf714cfc4362770464c47de9f2b726ef2b8ddd73de08739bc5bf4bc68cf4"
	silenceSyncMigrationChecksum   = "f8227841084329679f4af12c9b5ae08ab101c4c31968743616e671015179ce97"
)

type MigrationCoordinator interface {
	ApplyOwnedMigration(context.Context, string, uint, string, string, func(context.Context) error) error
}

func ApplyMigrations(ctx context.Context, coordinator MigrationCoordinator, repository *Repository) error {
	if coordinator == nil || repository == nil {
		return ErrRepositoryUnavailable
	}
	if err := coordinator.ApplyOwnedMigration(ctx, "monitoring", 1, "operator_state", operatorStateMigrationChecksum, repository.Prepare); err != nil {
		return err
	}
	return coordinator.ApplyOwnedMigration(ctx, "monitoring", 2, "silence_sync", silenceSyncMigrationChecksum, repository.PrepareSilenceSync)
}
