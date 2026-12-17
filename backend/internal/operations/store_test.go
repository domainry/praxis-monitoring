package operations

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOperationsO01O02O03RealExecution(t *testing.T) {
	db, err := sql.Open("pgx", testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// O01: Unknown telemetry -> status MUST be "unknown", NEVER "healthy"
	unknownMetrics := store.CollectDiagnostics("t1", false, false, 0)
	if len(unknownMetrics) < 3 || unknownMetrics[1].Status != "unknown" || unknownMetrics[2].Status != "unknown" {
		t.Fatalf("O01 expected unknown when upstream telemetry unavailable, got %+v", unknownMetrics)
	}
	// O01: Real backlog > 100 -> degraded with exact backlog count
	backlogMetrics := store.CollectDiagnostics("t1", true, true, 245)
	if backlogMetrics[1].Status != "degraded" || backlogMetrics[1].BacklogCount != 245 {
		t.Fatalf("O01 expected degraded with backlog 245, got %+v", backlogMetrics[1])
	}

	// O02: Unconfigured target service MUST fail closed (NEVER fake preflight_ok or succeeded)
	if _, err := store.ExecuteDataControl(ctx, "t1", "admin-1", "cmd-fail-1", "delete_preflight", "src-1", 0, 0, &HTTPTargetControlExecutor{}); !errors.Is(err, ErrTargetUnavailable) {
		t.Fatalf("O02 expected ErrTargetUnavailable when target is unconfigured, got %v", err)
	}

	// O02: Real HTTP target service returns real receipt_id and affected_count
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/operations/data-control" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"receipt_id":"rcpt-o02-777","affected_count":42,"summary":"rebuilt 42 docs"}`))
	}))
	defer targetSrv.Close()
	realCtrlExec := &HTTPTargetControlExecutor{Endpoints: map[string]string{"src-1": targetSrv.URL}}

	res, err := store.ExecuteDataControl(ctx, "t1", "admin-1", "cmd-rebuild-1", "rebuild_space", "src-1", 1, 0, realCtrlExec)
	if err != nil || res.RemoteReceiptID != "rcpt-o02-777" || res.AffectedCount != 42 || res.NewRevision != 2 {
		t.Fatalf("O02 expected real remote receipt and affected_count=42, got %+v err=%v", res, err)
	}
	// Stale revision conflict
	if _, err := store.ExecuteDataControl(ctx, "t1", "admin-1", "cmd-stale", "rebuild_space", "src-1", 1, 0, realCtrlExec); !errors.Is(err, ErrConflict) {
		t.Fatalf("O02 expected ErrConflict on stale revision, got %v", err)
	}

	// O03: Dead-letter run recovery requires trusted owner service + REAL rerun execution
	sched, err := store.UpsertSchedule(ScheduleDefinition{
		TenantID: "t1", OwnerService: "praxis-recorder", Name: "kb-sync", IntervalSeconds: 60, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.RecordScheduleRun(ScheduleRun{
		TenantID: "t1", ScheduleID: sched.ID, OwnerService: "praxis-recorder", Status: "dead_letter", Attempts: 3, ErrorText: "timeout",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Wrong owner service -> ErrForbidden
	if _, err := store.RecoverDeadLetterRun(ctx, "t1", "praxis-plugins", run.ID, &HTTPScheduleRunExecutor{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("O03 expected ErrForbidden for non-owner service, got %v", err)
	}
	// Correct owner service but unconfigured rerun executor -> MUST fail (not mark recovered!)
	if _, err := store.RecoverDeadLetterRun(ctx, "t1", "praxis-recorder", run.ID, &HTTPScheduleRunExecutor{}); !errors.Is(err, ErrRerunExecutorError) {
		t.Fatalf("O03 expected ErrRerunExecutorError when rerun endpoint unavailable, got %v", err)
	}

	// Real owning service rerun endpoint returns execution_id + outcome
	rerunSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"execution_id":"exec-o03-555","outcome":"succeeded"}`))
	}))
	defer rerunSrv.Close()
	realRerunExec := &HTTPScheduleRunExecutor{ServiceEndpoints: map[string]string{"praxis-recorder": rerunSrv.URL}}

	recovered, err := store.RecoverDeadLetterRun(ctx, "t1", "praxis-recorder", run.ID, realRerunExec)
	if err != nil || recovered.Status != "recovered" || recovered.RerunExecutionID != "exec-o03-555" || recovered.RerunOutcome != "succeeded" {
		t.Fatalf("O03 expected recovered with real execution_id, got %+v err=%v", recovered, err)
	}
}
