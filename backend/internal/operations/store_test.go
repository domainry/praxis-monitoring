package operations

import (
	"path/filepath"
	"testing"
)

func TestO01O02O03DiagnosticsDataRepairAndScheduleRecovery(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "ops.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// O01: Upstream unavailable reports "unknown"
	diags := store.CollectDiagnostics("t1", false, 150)
	if len(diags) != 3 || diags[1].Status != "degraded" || diags[2].Status != "unknown" {
		t.Fatalf("unexpected O01 diagnostics: %+v", diags)
	}

	// O02: Pause + version check + idempotent replay
	r1, err := store.ExecuteDataControl("t1", "admin-1", "cmd-pause-1", "pause", "space-1", 1, 0)
	if err != nil || r1.Replayed || r1.NewRevision != 2 {
		t.Fatalf("pause failed: %+v err=%v", r1, err)
	}
	// Replay same command_id -> returns exact same receipt without bumping revision!
	r1Replay, err := store.ExecuteDataControl("t1", "admin-1", "cmd-pause-1", "pause", "space-1", 1, 0)
	if err != nil || !r1Replay.Replayed || r1Replay.NewRevision != 2 {
		t.Fatalf("idempotent replay failed: %+v err=%v", r1Replay, err)
	}
	// Stale expectedRevision rejected with ErrConflict
	if _, err := store.ExecuteDataControl("t1", "admin-1", "cmd-resume-stale", "resume", "space-1", 1, 0); err != ErrConflict {
		t.Fatalf("expected ErrConflict for stale revision, got %v", err)
	}
	// Valid resume succeeds
	r2, err := store.ExecuteDataControl("t1", "admin-1", "cmd-resume-1", "resume", "space-1", 2, 0)
	if err != nil || r2.NewRevision != 3 {
		t.Fatalf("resume failed: %+v err=%v", r2, err)
	}

	// O03: Schedule definition + owner-only dead-letter recovery + idempotency
	sched, err := store.UpsertSchedule(ScheduleDefinition{TenantID: "t1", OwnerService: "praxis-recorder", Name: "todo_digest", IntervalSeconds: 300, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	dlRun, err := store.RecordScheduleRun(ScheduleRun{TenantID: "t1", ScheduleID: sched.ID, OwnerService: "praxis-recorder", Status: "dead_letter", Attempts: 3, ErrorText: "timeout"})
	if err != nil {
		t.Fatal(err)
	}
	// Non-owner service forbidden!
	if _, err := store.RecoverDeadLetterRun("t1", "other-service", dlRun.ID); err != ErrForbidden {
		t.Fatalf("expected ErrForbidden for non-owner schedule recovery, got %v", err)
	}
	// Owner service recovers once; second call is idempotent (no duplicate execution!)
	rec1, err := store.RecoverDeadLetterRun("t1", "praxis-recorder", dlRun.ID)
	if err != nil || rec1.Status != "recovered" || rec1.Attempts != 4 {
		t.Fatalf("recovery failed: %+v err=%v", rec1, err)
	}
	rec2, err := store.RecoverDeadLetterRun("t1", "praxis-recorder", dlRun.ID)
	if err != nil || rec2.Status != "recovered" || rec2.Attempts != 4 {
		t.Fatalf("idempotent recovery should not increment attempts: %+v err=%v", rec2, err)
	}
}
