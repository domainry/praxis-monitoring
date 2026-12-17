package operations

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"time"
)

var (
	ErrForbidden = errors.New("operation forbidden")
	ErrConflict  = errors.New("operation version conflict")
	ErrNotFound  = errors.New("operation target not found")
	ErrInvalid   = errors.New("invalid operation input")
)

// O01: Business Diagnostics & Capacity Snapshot
type DiagnosticMetric struct {
	Component    string `json:"component"` // database | capacity | queue_backlog | workers | permission_sync
	Status       string `json:"status"`    // healthy | degraded | unknown
	Summary      string `json:"summary"`
	Scope        string `json:"scope"`
	BacklogCount int    `json:"backlog_count,omitempty"`
	ObservedAt   int64  `json:"observed_at"`
	Detail       string `json:"detail,omitempty"`
}

// O02: Knowledge Data Repair & Recovery Operation Receipt
type DataControlOperation struct {
	CommandID        string `json:"command_id"`
	TenantID         string `json:"tenant_id"`
	Action           string `json:"action"` // pause | resume | set_concurrency | replay_failed | replay_permissions | reconcile_readonly | repair_registry | rebuild_doc | rebuild_space | delete_preflight
	TargetID         string `json:"target_id"`
	ActorID          string `json:"actor_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	NewRevision      int64  `json:"new_revision"`
	Status           string `json:"status"` // succeeded | preflight_ok | rejected
	Replayed         bool   `json:"replayed"`
	RemoteReceiptID  string `json:"remote_receipt_id,omitempty"`
	AffectedCount    int    `json:"affected_count,omitempty"`
	Detail           string `json:"detail,omitempty"`
	ExecutedAt       int64  `json:"executed_at"`
}

// O03: Unified Schedule Definition, Run & Dead-Letter Recovery
type ScheduleDefinition struct {
	ID              string `json:"id"`
	TenantID        string `json:"tenant_id"`
	OwnerService    string `json:"owner_service"`
	Name            string `json:"name"`
	IntervalSeconds int64  `json:"interval_seconds"`
	Enabled         bool   `json:"enabled"`
	Revision        int64  `json:"revision"`
	UpdatedAt       int64  `json:"updated_at"`
}

type ScheduleRun struct {
	ID               string `json:"id"`
	TenantID         string `json:"tenant_id"`
	ScheduleID       string `json:"schedule_id"`
	OwnerService     string `json:"owner_service"`
	Status           string `json:"status"` // succeeded | failed | dead_letter | recovered
	Attempts         int    `json:"attempts"`
	ErrorText        string `json:"error_text,omitempty"`
	RerunExecutionID string `json:"rerun_execution_id,omitempty"`
	RerunOutcome     string `json:"rerun_outcome,omitempty"`
	StartedAt        int64  `json:"started_at"`
	FinishedAt       int64  `json:"finished_at"`
}

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("PostgreSQL database required")
	}
	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS ops_data_targets (
			tenant_id TEXT NOT NULL,
			target_id TEXT NOT NULL,
			paused BIGINT NOT NULL DEFAULT 0,
			concurrency BIGINT NOT NULL DEFAULT 4,
			revision BIGINT NOT NULL DEFAULT 1,
			updated_at_ms BIGINT NOT NULL,
			PRIMARY KEY (tenant_id, target_id)
		)`,
		`CREATE TABLE IF NOT EXISTS ops_data_receipts (
			tenant_id TEXT NOT NULL,
			command_id TEXT NOT NULL,
			action TEXT NOT NULL,
			target_id TEXT NOT NULL,
			actor_id TEXT NOT NULL,
			new_revision BIGINT NOT NULL,
			status TEXT NOT NULL,
			remote_receipt_id TEXT NOT NULL DEFAULT '',
			affected_count BIGINT NOT NULL DEFAULT 0,
			detail TEXT NOT NULL DEFAULT '',
			executed_at_ms BIGINT NOT NULL,
			PRIMARY KEY (tenant_id, command_id)
		)`,
		`CREATE TABLE IF NOT EXISTS ops_schedules (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			owner_service TEXT NOT NULL,
			name TEXT NOT NULL,
			interval_seconds BIGINT NOT NULL,
			enabled BIGINT NOT NULL DEFAULT 1,
			revision BIGINT NOT NULL DEFAULT 1,
			updated_at_ms BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ops_schedule_runs (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			schedule_id TEXT NOT NULL,
			owner_service TEXT NOT NULL,
			status TEXT NOT NULL,
			attempts BIGINT NOT NULL DEFAULT 1,
			error_text TEXT NOT NULL DEFAULT '',
			rerun_execution_id TEXT NOT NULL DEFAULT '',
			rerun_outcome TEXT NOT NULL DEFAULT '',
			started_at_ms BIGINT NOT NULL,
			finished_at_ms BIGINT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

// --- O01: Diagnostics Snapshot (reports "unknown" when upstream telemetry is unavailable) ---

func (s *Store) CollectDiagnostics(tenantID string, upstreamKnown bool, upstreamHealthy bool, backlogCount int) []DiagnosticMetric {
	now := time.Now().UTC().UnixMilli()
	dbStatus := "healthy"
	if err := s.db.Ping(); err != nil {
		dbStatus = "degraded"
	}
	syncStatus := "unknown"
	syncSummary := "upstream telemetry unavailable"
	if upstreamKnown {
		if upstreamHealthy {
			syncStatus = "healthy"
			syncSummary = "all scraped targets healthy"
		} else {
			syncStatus = "degraded"
			syncSummary = "one or more upstream targets unhealthy"
		}
	}
	queueStatus := "unknown"
	queueSummary := "queue depth unavailable"
	if upstreamKnown {
		queueStatus = "healthy"
		if backlogCount > 100 {
			queueStatus = "degraded"
		}
		queueSummary = fmt.Sprintf("queue backlog: %d", backlogCount)
	}
	return []DiagnosticMetric{
		{Component: "database", Status: dbStatus, Summary: "PostgreSQL connectivity", Scope: tenantID, ObservedAt: now},
		{Component: "queue_backlog", Status: queueStatus, Summary: queueSummary, Scope: tenantID, BacklogCount: backlogCount, ObservedAt: now},
		{Component: "permission_sync", Status: syncStatus, Summary: syncSummary, Scope: tenantID, ObservedAt: now},
	}
}

// --- O02: Knowledge Data Control & Repair with Real Target Service Execution ---

func (s *Store) ExecuteDataControl(ctx context.Context, tenantID, actorID, commandID, action, targetID string, expectedRevision int64, concurrency int, executor ...TargetControlExecutor) (DataControlOperation, error) {
	if tenantID == "" || actorID == "" || commandID == "" || targetID == "" {
		return DataControlOperation{}, ErrInvalid
	}
	// Idempotent replay check
	var prev DataControlOperation
	err := s.db.QueryRow(`SELECT command_id, tenant_id, action, target_id, actor_id, new_revision, status, remote_receipt_id, affected_count, detail, executed_at_ms FROM ops_data_receipts WHERE tenant_id = $1 AND command_id = $2`,
		tenantID, commandID).Scan(&prev.CommandID, &prev.TenantID, &prev.Action, &prev.TargetID, &prev.ActorID, &prev.NewRevision, &prev.Status, &prev.RemoteReceiptID, &prev.AffectedCount, &prev.Detail, &prev.ExecutedAt)
	if err == nil {
		prev.Replayed = true
		return prev, nil
	}

	var exec TargetControlExecutor
	if len(executor) > 0 && executor[0] != nil {
		exec = executor[0]
	} else {
		exec = NewHTTPTargetControlExecutorFromEnv()
	}

	// Validate action and check optimistic revision BEFORE invoking target service
	var curRev int64
	err = s.db.QueryRow(`SELECT revision FROM ops_data_targets WHERE tenant_id = $1 AND target_id = $2`, tenantID, targetID).Scan(&curRev)
	if errors.Is(err, sql.ErrNoRows) {
		curRev = 1
	} else if err != nil {
		return DataControlOperation{}, err
	}
	if expectedRevision > 0 && expectedRevision != curRev {
		return DataControlOperation{}, ErrConflict
	}

	var remoteReceipt TargetControlReceipt
	requiresRemote := false
	switch action {
	case "pause", "resume":
	case "set_concurrency":
		if concurrency < 1 || concurrency > 64 {
			return DataControlOperation{}, ErrInvalid
		}
	case "reconcile_readonly", "delete_preflight", "replay_failed", "replay_permissions", "repair_registry", "rebuild_doc", "rebuild_space":
		requiresRemote = true
	default:
		return DataControlOperation{}, ErrInvalid
	}

	if requiresRemote {
		receipt, remoteErr := exec.Execute(ctx, TargetControlRequest{
			TenantID:  tenantID,
			CommandID: commandID,
			Action:    action,
			TargetID:  targetID,
			ActorID:   actorID,
		})
		if remoteErr != nil {
			return DataControlOperation{}, remoteErr
		}
		remoteReceipt = receipt
	}

	now := time.Now().UTC().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return DataControlOperation{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`INSERT INTO ops_data_targets (tenant_id, target_id, paused, concurrency, revision, updated_at_ms)
 VALUES ($1, $2, 0, 4, 1, $3) ON CONFLICT (tenant_id, target_id) DO NOTHING`, tenantID, targetID, now); err != nil {
		return DataControlOperation{}, err
	}
	var paused, curConc int
	err = tx.QueryRow(`SELECT paused, concurrency, revision FROM ops_data_targets WHERE tenant_id = $1 AND target_id = $2 FOR UPDATE`, tenantID, targetID).Scan(&paused, &curConc, &curRev)
	if err != nil {
		return DataControlOperation{}, err
	}
	if expectedRevision > 0 && expectedRevision != curRev {
		return DataControlOperation{}, ErrConflict
	}

	nextRev := curRev
	status := "succeeded"
	detail := action
	switch action {
	case "pause":
		paused = 1
		nextRev++
	case "resume":
		paused = 0
		nextRev++
	case "set_concurrency":
		curConc = concurrency
		nextRev++
	case "reconcile_readonly", "delete_preflight":
		status = "preflight_ok"
		if remoteReceipt.Summary != "" {
			detail = remoteReceipt.Summary
		}
	case "replay_failed", "replay_permissions", "repair_registry", "rebuild_doc", "rebuild_space":
		nextRev++
		if remoteReceipt.Summary != "" {
			detail = remoteReceipt.Summary
		}
	}

	if nextRev != curRev {
		_, err = tx.Exec(`UPDATE ops_data_targets SET paused = $1, concurrency = $2, revision = $3, updated_at_ms = $4 WHERE tenant_id = $5 AND target_id = $6`,
			paused, curConc, nextRev, now, tenantID, targetID)
		if err != nil {
			return DataControlOperation{}, err
		}
	}
	_, err = tx.Exec(`INSERT INTO ops_data_receipts (tenant_id, command_id, action, target_id, actor_id, new_revision, status, remote_receipt_id, affected_count, detail, executed_at_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		tenantID, commandID, action, targetID, actorID, nextRev, status, remoteReceipt.RemoteReceiptID, remoteReceipt.AffectedCount, detail, now)
	if err != nil {
		return DataControlOperation{}, err
	}
	if err := tx.Commit(); err != nil {
		return DataControlOperation{}, err
	}
	return DataControlOperation{
		CommandID: commandID, TenantID: tenantID, Action: action, TargetID: targetID, ActorID: actorID,
		ExpectedRevision: expectedRevision, NewRevision: nextRev, Status: status, Replayed: false,
		RemoteReceiptID: remoteReceipt.RemoteReceiptID, AffectedCount: remoteReceipt.AffectedCount,
		Detail: detail, ExecutedAt: now,
	}, nil
}

// --- O03: Unified Schedule Definitions & Owner-Enforced Dead-Letter Recovery ---

func (s *Store) UpsertSchedule(def ScheduleDefinition) (ScheduleDefinition, error) {
	if def.TenantID == "" || def.OwnerService == "" || def.Name == "" || def.IntervalSeconds < 10 {
		return ScheduleDefinition{}, ErrInvalid
	}
	now := time.Now().UTC().UnixMilli()
	if def.ID == "" {
		def.ID = newID("sched")
		def.Revision = 1
	} else {
		var prev int64
		_ = s.db.QueryRow(`SELECT revision FROM ops_schedules WHERE id = $1 AND tenant_id = $2`, def.ID, def.TenantID).Scan(&prev)
		def.Revision = prev + 1
	}
	def.UpdatedAt = now
	en := 0
	if def.Enabled {
		en = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO ops_schedules (id, tenant_id, owner_service, name, interval_seconds, enabled, revision, updated_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT(id) DO UPDATE SET interval_seconds=excluded.interval_seconds, enabled=excluded.enabled, revision=excluded.revision, updated_at_ms=excluded.updated_at_ms
	`, def.ID, def.TenantID, def.OwnerService, def.Name, def.IntervalSeconds, en, def.Revision, now)
	return def, err
}

func (s *Store) RecordScheduleRun(run ScheduleRun) (ScheduleRun, error) {
	if run.ID == "" {
		run.ID = newID("srun")
	}
	now := time.Now().UTC().UnixMilli()
	if run.StartedAt == 0 {
		run.StartedAt = now
	}
	if run.FinishedAt == 0 {
		run.FinishedAt = now
	}
	_, err := s.db.Exec(`
		INSERT INTO ops_schedule_runs (id, tenant_id, schedule_id, owner_service, status, attempts, error_text, started_at_ms, finished_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, run.ID, run.TenantID, run.ScheduleID, run.OwnerService, run.Status, run.Attempts, run.ErrorText, run.StartedAt, run.FinishedAt)
	return run, err
}

// RecoverDeadLetterRun enforces O03: ONLY the owning service (verified via trusted identity) may execute recovery,
// and recovery MUST trigger a real rerun on the owning service and record its execution receipt before marking recovered.
func (s *Store) RecoverDeadLetterRun(ctx context.Context, tenantID, callerService, runID string, executor ...ScheduleRunExecutor) (ScheduleRun, error) {
	var run ScheduleRun
	err := s.db.QueryRow(`SELECT id, tenant_id, schedule_id, owner_service, status, attempts, error_text, rerun_execution_id, rerun_outcome, started_at_ms, finished_at_ms FROM ops_schedule_runs WHERE id = $1 AND tenant_id = $2`,
		runID, tenantID).Scan(&run.ID, &run.TenantID, &run.ScheduleID, &run.OwnerService, &run.Status, &run.Attempts, &run.ErrorText, &run.RerunExecutionID, &run.RerunOutcome, &run.StartedAt, &run.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ScheduleRun{}, ErrNotFound
	}
	if err != nil {
		return ScheduleRun{}, err
	}
	if callerService == "" || run.OwnerService != callerService {
		return ScheduleRun{}, ErrForbidden
	}
	if run.Status == "recovered" {
		return run, nil
	}
	if run.Status != "dead_letter" && run.Status != "failed" {
		return ScheduleRun{}, ErrConflict
	}

	var exec ScheduleRunExecutor
	if len(executor) > 0 && executor[0] != nil {
		exec = executor[0]
	} else {
		exec = NewHTTPScheduleRunExecutorFromEnv()
	}
	execID, outcome, rerunErr := exec.TriggerRerun(ctx, run)
	if rerunErr != nil {
		return run, rerunErr
	}

	now := time.Now().UTC().UnixMilli()
	res, err := s.db.Exec(`UPDATE ops_schedule_runs SET status = 'recovered', attempts = attempts + 1, rerun_execution_id = $1, rerun_outcome = $2, finished_at_ms = $3 WHERE id = $4 AND tenant_id = $5 AND status IN ('dead_letter','failed')`,
		execID, outcome, now, runID, tenantID)
	if err != nil {
		return ScheduleRun{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		run.Status = "recovered"
		run.Attempts++
		run.RerunExecutionID = execID
		run.RerunOutcome = outcome
		run.FinishedAt = now
	}
	return run, nil
}
