package store

import (
	"path/filepath"
	"testing"
)

func TestAttentionActivityTransactionalAndIdempotent(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	workspace, err := db.CreateWorkspace(ctx, Workspace{Name: "work", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(ctx, Task{WorkspaceID: workspace.ID, Title: "task"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := db.ReserveSession(ctx, task.ID, "opencode", "server", "ses_1", workspace.RootDir, false, "")
	if err != nil {
		t.Fatal(err)
	}
	session, err = db.ConfirmSession(ctx, session, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SyncAttention(ctx, session.ID, []string{"p1"}, []string{"f1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncAttention(ctx, session.ID, []string{"p1"}, []string{"f1"}); err != nil {
		t.Fatal(err)
	}
	activities, err := db.Activities(ctx, task.ID)
	if err != nil || len(activities) != 4 || activities[0].Actor != "monitor" || activities[1].Actor != "monitor" {
		t.Fatalf("activities = %+v, %v", activities, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db = reopened
	if err := db.SyncAttention(ctx, session.ID, []string{"p1"}, []string{"f1"}); err != nil {
		t.Fatal(err)
	}
	activities, err = db.Activities(ctx, task.ID)
	if err != nil || len(activities) != 4 {
		t.Fatalf("activity duplicated after restart: %+v, %v", activities, err)
	}
	if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER fail_attention BEFORE INSERT ON task_activities WHEN NEW.kind = 'attention_changed' BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncAttention(ctx, session.ID, nil, nil); err == nil {
		t.Fatal("expected activity failure")
	}
	var count int
	if err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM session_attention_requests`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("request changes were not rolled back: count=%d, err=%v", count, err)
	}
}
