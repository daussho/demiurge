package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskPersistenceAndHistory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "demiurge.db")
	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	work, err := s.CreateWorkspace(ctx, Workspace{Name: " Work ", RootDir: root})
	if err != nil || work.Name != "Work" {
		t.Fatalf("workspace = %+v, %v", work, err)
	}
	if _, err := s.CreateWorkspace(ctx, Workspace{Name: "Duplicate", RootDir: root}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate root: %v", err)
	}
	personal, err := s.CreateWorkspace(ctx, Workspace{Name: "Personal", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateProject(ctx, Project{Name: "Personal project", WorkspaceID: personal.ID})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateTask(ctx, Task{Title: "A", WorkspaceID: work.ID})
	if err != nil || first.Lifecycle != "TODO" {
		t.Fatalf("task A = %+v, %v", first, err)
	}
	active := "IN_PROGRESS"
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{Lifecycle: &active}); err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateTask(ctx, Task{Title: "B", WorkspaceID: work.ID})
	if err != nil || second.Lifecycle != "TODO" {
		t.Fatalf("task B = %+v, %v", second, err)
	}
	foreignProject, _ := json.Marshal(project.ID)
	title := "Rejected metadata"
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{ProjectID: foreignProject, Title: &title}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-workspace project: %v", err)
	}
	derived := "NEED_REVIEW"
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{Lifecycle: &derived}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("derived status accepted: %v", err)
	}
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{Lifecycle: &active}); err != nil {
		t.Fatal(err)
	}
	history, err := s.Activities(ctx, first.ID)
	if err != nil || len(history) != 2 || history[0].Kind != "lifecycle_changed" {
		t.Fatalf("history = %+v, %v", history, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	tasks, err := reopened.Tasks(ctx, work.ID, 0)
	if err != nil || len(tasks) != 2 || tasks[0].Title != "B" || tasks[1].Title != "A" || tasks[1].Lifecycle != active {
		t.Fatalf("tasks after restart = %+v, %v", tasks, err)
	}
}

func TestBackupBeforeSessionMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	script, err := migrations.ReadFile("migrations/00001_board.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.Split(string(script), "-- +goose Down")[0]
	if _, err = db.ExecContext(ctx, up); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY, version_id INTEGER NOT NULL, is_applied INTEGER NOT NULL, tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP);
		INSERT INTO goose_db_version(version_id,is_applied) VALUES (0,1), (1,1);
		INSERT INTO workspaces(name,root_dir) VALUES ('Before migration','/example');`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	backups, err := filepath.Glob(path + ".before-migration-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v", backups, err)
	}
	snapshot, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	var name string
	if err := snapshot.QueryRowContext(ctx, "SELECT name FROM workspaces").Scan(&name); err != nil || name != "Before migration" {
		t.Fatalf("backup data = %q, %v", name, err)
	}
}
