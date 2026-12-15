package operations

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrForbidden = errors.New("operation forbidden")
	ErrConflict  = errors.New("operation version conflict")
	ErrNotFound  = errors.New("operation target not found")
	ErrInvalid   = errors.New("invalid operation input")
)

// O01: Business Diagnostics & Capacity Snapshot
type DiagnosticMetric struct {
	Component   string `json:"component"` // database | capacity | queue_backlog | workers | permission_sync
	Status      string `json:"status"`    // healthy | degraded | unknown
	Summary     string `json:"summary"`
	Scope       string `json:"scope"`
	ObservedAt  int64  `json:"observed_at"`
	Detail      string `json:"detail,omitempty"`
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
	ID           string `json:"id"`
	TenantID     string `json:"tenant_id"`
	ScheduleID   string `json:"schedule_id"`
	OwnerService string `json:"owner_service"`
	Status       string `json:"status"` // succeeded | failed | dead_letter | recovered
	Attempts     int    `json:"attempts"`
	ErrorText    string `json:"error_text,omitempty"`
	StartedAt    int64  `json:"started_at"`
	FinishedAt   int64  `json:"finished_at"`
}

type Store struct {
	db *sql.DB
}

func NewStore(dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		dbPath = ":memory:"
	} else {
		dbPath = filepath.Clean(dbPath)
	}
	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = dbPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS ops_data_targets (
			tenant_id TEXT NOT NULL,
			target_id TEXT NOT NULL,
			paused INTEGER NOT NULL DEFAULT 0,
			concurrency INTEGER NOT NULL DEFAULT 4,
			revision INTEGER NOT NULL DEFAULT 1,
			updated_at_ms INTEGER NOT NULL,
			PRIMARY KEY (tenant_id, target_id)
		)`,
		`CREATE TABLE IF NOT EXISTS ops_data_receipts (
			tenant_id TEXT NOT NULL,
			command_id TEXT NOT NULL,
			action TEXT NOT NULL,
			target_id TEXT NOT NULL,
			actor_id TEXT NOT NULL,
			new_revision INTEGER NOT NULL,
			status TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			executed_at_ms INTEGER NOT NULL,
			PRIMARY KEY (tenant_id, command_id)
		)`,
		`CREATE TABLE IF NOT EXISTS ops_schedules (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			owner_service TEXT NOT NULL,
			name TEXT NOT NULL,
			interval_seconds INTEGER NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			revision INTEGER NOT NULL DEFAULT 1,
			updated_at_ms INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ops_schedule_runs (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			schedule_id TEXT NOT NULL,
			owner_service TEXT NOT NULL,
			status TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 1,
			error_text TEXT NOT NULL DEFAULT '',
			started_at_ms INTEGER NOT NULL,
			finished_at_ms INTEGER NOT NULL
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

func (s *Store) CollectDiagnostics(tenantID string, upstreamHealthy bool, backlogCount int) []DiagnosticMetric {
	now := time.Now().UTC().UnixMilli()
	dbStatus := "healthy"
	if err := s.db.Ping(); err != nil {
		dbStatus = "degraded"
	}
	syncStatus := "healthy"
	if !upstreamHealthy {
		syncStatus = "unknown"
	}
	queueStatus := "healthy"
	if backlogCount > 100 {
		queueStatus = "degraded"
	}
	return []DiagnosticMetric{
		{Component: "database", Status: dbStatus, Summary: "SQLite WAL operational", Scope: tenantID, ObservedAt: now},
		{Component: "queue_backlog", Status: queueStatus, Summary: "ingestion & permission queue", Scope: tenantID, ObservedAt: now},
		{Component: "permission_sync", Status: syncStatus, Summary: "source ACL sync", Scope: tenantID, ObservedAt: now},
	}
}

// --- O02: Knowledge Data Control & Repair with Idempotent Receipts & Optimistic Revision ---

func (s *Store) ExecuteDataControl(tenantID, actorID, commandID, action, targetID string, expectedRevision int64, concurrency int) (DataControlOperation, error) {
	if tenantID == "" || actorID == "" || commandID == "" || targetID == "" {
		return DataControlOperation{}, ErrInvalid
	}
	// Idempotent replay check
	var prev DataControlOperation
	err := s.db.QueryRow(`SELECT command_id, tenant_id, action, target_id, actor_id, new_revision, status, detail, executed_at_ms FROM ops_data_receipts WHERE tenant_id = ? AND command_id = ?`,
		tenantID, commandID).Scan(&prev.CommandID, &prev.TenantID, &prev.Action, &prev.TargetID, &prev.ActorID, &prev.NewRevision, &prev.Status, &prev.Detail, &prev.ExecutedAt)
	if err == nil {
		prev.Replayed = true
		return prev, nil
	}

	now := time.Now().UTC().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return DataControlOperation{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var paused, curConc int
	var curRev int64
	err = tx.QueryRow(`SELECT paused, concurrency, revision FROM ops_data_targets WHERE tenant_id = ? AND target_id = ?`, tenantID, targetID).Scan(&paused, &curConc, &curRev)
	if errors.Is(err, sql.ErrNoRows) {
		curRev = 1
		curConc = 4
		_, _ = tx.Exec(`INSERT INTO ops_data_targets (tenant_id, target_id, paused, concurrency, revision, updated_at_ms) VALUES (?, ?, 0, 4, 1, ?)`, tenantID, targetID, now)
	} else if err != nil {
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
		if concurrency < 1 || concurrency > 64 {
			return DataControlOperation{}, ErrInvalid
		}
		curConc = concurrency
		nextRev++
	case "reconcile_readonly", "delete_preflight":
		status = "preflight_ok"
	case "replay_failed", "replay_permissions", "repair_registry", "rebuild_doc", "rebuild_space":
		nextRev++
	default:
		return DataControlOperation{}, ErrInvalid
	}

	if nextRev != curRev {
		_, err = tx.Exec(`UPDATE ops_data_targets SET paused = ?, concurrency = ?, revision = ?, updated_at_ms = ? WHERE tenant_id = ? AND target_id = ?`,
			paused, curConc, nextRev, now, tenantID, targetID)
		if err != nil {
			return DataControlOperation{}, err
		}
	}
	_, err = tx.Exec(`INSERT INTO ops_data_receipts (tenant_id, command_id, action, target_id, actor_id, new_revision, status, detail, executed_at_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tenantID, commandID, action, targetID, actorID, nextRev, status, detail, now)
	if err != nil {
		return DataControlOperation{}, err
	}
	if err := tx.Commit(); err != nil {
		return DataControlOperation{}, err
	}
	return DataControlOperation{
		CommandID: commandID, TenantID: tenantID, Action: action, TargetID: targetID, ActorID: actorID,
		ExpectedRevision: expectedRevision, NewRevision: nextRev, Status: status, Replayed: false, Detail: detail, ExecutedAt: now,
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
		_ = s.db.QueryRow(`SELECT revision FROM ops_schedules WHERE id = ? AND tenant_id = ?`, def.ID, def.TenantID).Scan(&prev)
		def.Revision = prev + 1
	}
	def.UpdatedAt = now
	en := 0
	if def.Enabled {
		en = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO ops_schedules (id, tenant_id, owner_service, name, interval_seconds, enabled, revision, updated_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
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
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, run.ID, run.TenantID, run.ScheduleID, run.OwnerService, run.Status, run.Attempts, run.ErrorText, run.StartedAt, run.FinishedAt)
	return run, err
}

// RecoverDeadLetterRun enforces O03: ONLY the owning service may execute recovery, and recovery is idempotent (at-most-once transition).
func (s *Store) RecoverDeadLetterRun(tenantID, callerService, runID string) (ScheduleRun, error) {
	var run ScheduleRun
	err := s.db.QueryRow(`SELECT id, tenant_id, schedule_id, owner_service, status, attempts, error_text, started_at_ms, finished_at_ms FROM ops_schedule_runs WHERE id = ? AND tenant_id = ?`,
		runID, tenantID).Scan(&run.ID, &run.TenantID, &run.ScheduleID, &run.OwnerService, &run.Status, &run.Attempts, &run.ErrorText, &run.StartedAt, &run.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ScheduleRun{}, ErrNotFound
	}
	if err != nil {
		return ScheduleRun{}, err
	}
	if run.OwnerService != callerService {
		return ScheduleRun{}, ErrForbidden
	}
	if run.Status == "recovered" {
		return run, nil
	}
	if run.Status != "dead_letter" && run.Status != "failed" {
		return ScheduleRun{}, ErrConflict
	}
	now := time.Now().UTC().UnixMilli()
	res, err := s.db.Exec(`UPDATE ops_schedule_runs SET status = 'recovered', attempts = attempts + 1, finished_at_ms = ? WHERE id = ? AND tenant_id = ? AND status IN ('dead_letter','failed')`,
		now, runID, tenantID)
	if err != nil {
		return ScheduleRun{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		run.Status = "recovered"
		run.Attempts++
		run.FinishedAt = now
	}
	return run, nil
}
