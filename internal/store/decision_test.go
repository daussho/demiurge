package store

import (
	"path/filepath"
	"testing"
)

func TestDecisionCheckpointRevisionAndAtomicity(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ws, err := db.CreateWorkspace(ctx, Workspace{Name: "work", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(ctx, Task{WorkspaceID: ws.ID, Title: "task"})
	if err != nil {
		t.Fatal(err)
	}
	active := "IN_PROGRESS"
	if _, err := db.UpdateTask(ctx, task.ID, TaskPatch{Lifecycle: &active}); err != nil {
		t.Fatal(err)
	}
	session, err := db.ReserveSession(ctx, task.ID, "test", "server", "session", ws.RootDir, false, "")
	if err != nil {
		t.Fatal(err)
	}
	session, err = db.ConfirmSession(ctx, session, false)
	if err != nil {
		t.Fatal(err)
	}
	_, revision, err := db.DecisionTask(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.SaveDecision(ctx, session.ID, revision, "turn-1", "RESULT_READY", "test", .5)
	if err != nil || !saved {
		t.Fatalf("save: %v %v", saved, err)
	}
	saved, err = db.SaveDecision(ctx, session.ID, revision, "turn-1", "RESULT_READY", "test", .5)
	if err != nil || saved {
		t.Fatalf("duplicate: %v %v", saved, err)
	}
	saved, err = db.ReplaceDecision(ctx, session.ID, revision, "turn-1", "NO_ACTION", "local-qwen", .9)
	if err != nil || !saved {
		t.Fatalf("replace: %v %v", saved, err)
	}
	checkpoint, err := db.LatestDecision(ctx, session.ID)
	if err != nil || checkpoint.Outcome != "NO_ACTION" || checkpoint.Model != "local-qwen" || checkpoint.Confidence != .9 {
		t.Fatalf("replaced checkpoint = %+v, %v", checkpoint, err)
	}
	hold := "ON_HOLD"
	if _, err := db.UpdateTask(ctx, task.ID, TaskPatch{Lifecycle: &hold}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateTask(ctx, task.ID, TaskPatch{Lifecycle: &active}); err != nil {
		t.Fatal(err)
	}
	saved, err = db.SaveDecision(ctx, session.ID, revision, "turn-2", "RESULT_READY", "test", .5)
	if err != nil || saved {
		t.Fatalf("stale revision accepted: %v %v", saved, err)
	}
	_, revision, err = db.DecisionTask(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER fail_decision BEFORE INSERT ON task_activities WHEN NEW.kind = 'decision_evaluated' BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveDecision(ctx, session.ID, revision, "turn-2", "RESULT_READY", "test", .5); err == nil {
		t.Fatal("expected activity failure")
	}
	var count int
	if err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM decision_checkpoints`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("checkpoint rollback count=%d err=%v", count, err)
	}
}
